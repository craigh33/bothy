package stack

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

func (s *Stack) Addon(name string) error {
	controller := os.Getenv("SEALED_SECRETS_CONTROLLER_NAME")
	if controller == "" {
		controller = "sealed-secrets-controller"
	}
	namespace := os.Getenv("SEALED_SECRETS_NAMESPACE")
	if namespace == "" {
		namespace = "kube-system"
	}
	switch name {
	case "namespace":
		meta := object{"name": s.Namespace}
		verb := "apply"
		if s.Owner != "" {
			existing, err := output(s.Kube("get", "namespace", s.Namespace, "--ignore-not-found", "-o", "name"))
			if err != nil {
				return err
			}
			if existing != "" {
				return s.Verify()
			}
			meta["labels"] = object{"bothy.dev/workspace": s.Owner}
			verb = "create"
		}
		b, err := json.Marshal(object{"apiVersion": "v1", "kind": "Namespace", "metadata": meta})
		if err != nil {
			return err
		}
		cmd := s.Kube(verb, "-f", "-")
		cmd.Stdin = bytes.NewReader(b)
		if err = Run(cmd); err != nil {
			return err
		}
		return Run(s.Kube("wait", "--for=jsonpath={.status.phase}=Active", "namespace/"+s.Namespace, "--timeout=60s"))
	case "sealed-secrets":
		version := os.Getenv("SEALED_SECRETS_VERSION")
		if version == "" {
			version = "v0.28.0"
		}
		path := os.Getenv("SEALED_SECRETS_URL")
		if path == "" {
			path = "https://github.com/bitnami-labs/sealed-secrets/releases/download/" + version + "/controller.yaml"
		}
		for _, args := range [][]string{{"apply", "-f", path}, {"wait", "--for=condition=Established", "crd/sealedsecrets.bitnami.com", "--timeout=180s"}, {"-n", namespace, "rollout", "status", "deployment/" + controller, "--timeout=240s"}} {
			if err := Run(exec.Command("kubectl", append([]string{"--context", s.Context}, args...)...)); err != nil {
				return err
			}
		}
		return nil
	case "secrets":
		for id, path := range s.Plan.Secrets {
			data, err := s.Kube("create", "secret", "generic", id, "--from-env-file="+path, "--dry-run=client", "-o", "json").Output()
			if err != nil {
				return err
			}
			seal := exec.Command("kubeseal", "--context", s.Context, "--format", "yaml", "--scope", "strict", "--controller-name", controller, "--controller-namespace", namespace)
			seal.Stdin = bytes.NewReader(data)
			seal.Stderr = os.Stderr
			sealed, err := seal.Output()
			if err != nil {
				return err
			}
			apply := s.Kube("apply", "-f", "-")
			apply.Stdin = bytes.NewReader(sealed)
			if err = Run(apply); err != nil {
				return err
			}
			if err = Run(s.Kube("wait", "--for=condition=Synced", "sealedsecret/"+id, "--timeout=60s")); err != nil {
				return err
			}
		}
		return nil
	case "inotify":
		nodes, err := s.nodes()
		if err != nil {
			return err
		}
		for _, n := range nodes {
			value, err := output(s.node(n, "sysctl", "-n", "fs.inotify.max_user_instances"))
			if err != nil {
				return err
			}
			count, err := strconv.Atoi(value)
			if err != nil {
				return err
			}
			if count < 512 {
				if err = Run(s.node(n, "sysctl", "-w", "fs.inotify.max_user_instances=512")); err != nil {
					return err
				}
			}
		}
		return nil
	case "aws-services", "lambdas":
		return s.ministack(name)
	case "restore", "seed", "api-keys":
		db := os.Getenv("POSTGRES_DATABASE")
		if db == "" {
			db = "postgres"
		}
		return s.Database("postgres", name, db, os.Getenv("POSTGRES_DUMP"), os.Getenv("SEED_FILE"), true)
	case "databases", "unleash":
		dbs := s.Plan.Databases
		if name == "unleash" {
			dbs = []string{"unleash"}
		}
		if err := Run(s.Kube("rollout", "status", "deployment/postgres", "--timeout=180s")); err != nil {
			return err
		}
		for _, db := range dbs {
			cmd := s.Kube("exec", "-i", "deployment/postgres", "--", "psql", "-U", "postgres", "-d", "postgres", "-v", "ON_ERROR_STOP=1", "--set=db="+db)
			cmd.Stdin = strings.NewReader(`SELECT format('CREATE DATABASE %I', :'db') WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = :'db') \gexec` + "\n")
			if err := Run(cmd); err != nil {
				return err
			}
		}
		if name == "databases" {
			return nil
		}
	case "postgres", "lgtm", "valkey", "ministack":
	default:
		if !slices.Contains(s.Plan.Extensions, name) {
			return fmt.Errorf("unknown add-on %s", name)
		}
	}
	if (name == "postgres" || slices.Contains(s.Plan.Presets, name)) && Services[name].Secret != "" {
		secrets := []string{Services[name].Secret}
		if name == "mysql" {
			secrets = append(secrets, "bothy-mysql-root")
		}
		for _, secret := range secrets {
			existing, err := output(s.Kube("get", "secret", secret, "--ignore-not-found", "-o", "name"))
			if err != nil {
				return err
			}
			if existing != "" {
				continue
			}
			password := make([]byte, 36)
			if _, err = rand.Read(password); err != nil {
				return err
			}
			value := base64.RawURLEncoding.EncodeToString(password)
			var fields map[string]string
			switch secret {
			case "bothy-database":
				fields = map[string]string{"PGUSER": "postgres", "PGPASSWORD": value}
			case "bothy-postgis":
				fields = map[string]string{"POSTGRES_USER": "postgres", "POSTGRES_DB": "app", "POSTGRES_PASSWORD": value}
			case "bothy-mysql":
				fields = map[string]string{"MYSQL_USER": "bothy", "MYSQL_DATABASE": "app", "MYSQL_PASSWORD": value,
					"client.cnf": "[client]\nuser=bothy\npassword=" + value + "\n"}
			case "bothy-mysql-root":
				fields = map[string]string{"MYSQL_ROOT_PASSWORD": value}
			case "bothy-rabbitmq":
				fields = map[string]string{"RABBITMQ_DEFAULT_USER": "bothy", "RABBITMQ_DEFAULT_PASS": value}
			default:
				return fmt.Errorf("unknown add-on secret %s", secret)
			}
			data, err := json.Marshal(object{"apiVersion": "v1", "kind": "Secret", "metadata": object{"name": secret}, "stringData": fields})
			if err != nil {
				return err
			}
			cmd := s.Kube("create", "-f", "-")
			cmd.Stdin = bytes.NewReader(data)
			if err = Run(cmd); err != nil {
				return err
			}
		}
	}
	if slices.Contains([]string{"postgres", "valkey", "ministack"}, name) {
		if err := Run(s.Kube("apply", "-f", filepath.Join(s.Root, local, name, "resources/pvc.yaml"))); err != nil {
			return err
		}
	}
	if err := Run(s.Kube("apply", "-k", filepath.Join(s.Out, "addons", name))); err != nil {
		return err
	}
	timeout := "--timeout=300s"
	if name == "lgtm" {
		timeout = "--timeout=900s"
	}
	if err := Run(s.Kube("rollout", "status", "deployment/"+name, timeout)); err != nil {
		return err
	}
	if name == "lgtm" {
		if err := Run(s.Kube("rollout", "status", "deployment/alloy", "--timeout=180s")); err != nil {
			return err
		}
		if slices.Contains(s.Plan.Addons, "ministack") {
			return Run(s.Kube("rollout", "status", "daemonset/vector", "--timeout=180s"))
		}
	}
	if name == "unleash" && len(s.Plan.Flags) > 0 {
		endpoint, stop, err := s.tunnel(name, "4242")
		if err != nil {
			return err
		}
		defer stop()
		return seedFlags(endpoint, s.Plan.Flags)
	}
	return nil
}

var DatabaseName = regexp.MustCompile("^[A-Za-z_][A-Za-z0-9_-]*$")

func (s *Stack) Database(service, op, db, input, file string, replace bool) error {
	if !DatabaseName.MatchString(db) {
		return errors.New("expected a local database name")
	}
	if service == "mysql" && op == "connect" {
		cmd := s.Kube("exec", "-it", "deployment/mysql", "--", "mysql", "--defaults-extra-file=/etc/bothy/client.cnf", "--database="+db)
		cmd.Stdin = os.Stdin
		return Run(cmd)
	}
	if service != "postgres" && service != "postgis" {
		return errors.New("choose postgres or postgis for this database operation")
	}
	target := "deployment/" + service
	if op == "restore" {
		if input == "" || !replace {
			return errors.New("restore requires --input SNAPSHOT and --replace")
		}
		f, err := os.Open(input)
		if err != nil {
			return err
		}
		defer f.Close()
		var header [5]byte
		if _, err = io.ReadFull(f, header[:]); err != nil || string(header[:]) != "PGDMP" {
			return errors.New("expected a PostgreSQL custom-format snapshot")
		}
		if _, err = f.Seek(0, io.SeekStart); err != nil {
			return err
		}
		if s.Owner != "" {
			if err = s.Verify(); err != nil {
				return err
			}
		}
		cmd := s.Kube("exec", "-i", target, "--", "pg_restore", "-U", "postgres", "-d", db, "--clean", "--if-exists", "--no-owner", "--no-privileges", "--single-transaction")
		cmd.Stdin = f
		if err = Run(cmd); err != nil {
			return err
		}
		file = ""
		if s.Owner == "" {
			file = os.Getenv("POST_RESTORE_SQL")
		}
	} else if op == "snapshot" {
		if file == "" {
			return errors.New("provide --output for your database snapshot")
		}
		f, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		cmd := s.Kube("exec", target, "--", "pg_dump", "-Fc", "-U", "postgres", "-d", db)
		cmd.Stdout = f
		if err = errors.Join(Run(cmd), f.Close()); err != nil {
			os.Remove(file)
		}
		return err
	} else if op == "connect" {
		cmd := s.Kube("exec", "-it", target, "--", "psql", "-U", "postgres", "-d", db)
		cmd.Stdin = os.Stdin
		return Run(cmd)
	} else if file == "" {
		return errors.New("set SEED_FILE to a local SQL file")
	}
	if file != "" {
		f, err := os.Open(file)
		if err != nil {
			return err
		}
		defer f.Close()
		cmd := s.Kube("exec", "-i", target, "--", "psql", "-U", "postgres", "-d", db, "--set=ON_ERROR_STOP=1", "--file=-")
		cmd.Stdin = f
		if err = Run(cmd); err != nil {
			return err
		}
	}
	if op == "restore" {
		if err := Run(s.Kube("exec", target, "--", "psql", "-U", "postgres", "-d", db, "-c", "ANALYZE")); err != nil {
			return err
		}
		return s.Reclaim()
	}
	return nil
}

func (s *Stack) tunnel(name, port string) (string, func(), error) {
	cmd := s.Kube("port-forward", "--address=127.0.0.1", "service/"+name, ":"+port)
	f, err := os.CreateTemp("", "bothy-forward-")
	if err != nil {
		return "", nil, err
	}
	defer os.Remove(f.Name())
	cmd.Stdout = f
	cmd.Stderr = f
	err = cmd.Start()
	f.Close()
	if err != nil {
		return "", nil, err
	}
	stop := func() { cmd.Process.Kill(); cmd.Wait() }
	re := regexp.MustCompile(`Forwarding from 127\.0\.0\.1:([0-9]+) -> ` + port)
	for range 300 {
		data, e := os.ReadFile(f.Name())
		if e != nil {
			stop()
			return "", nil, e
		}
		if match := re.FindSubmatch(data); match != nil {
			return "http://127.0.0.1:" + string(match[1]), stop, nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	stop()
	return "", nil, fmt.Errorf("timed out connecting to %s", name)
}

func seedFlags(endpoint string, flags map[string]bool) error {
	client := http.Client{Timeout: 20 * time.Second}
	base := endpoint + "/api/admin/projects/default/features"
	post := func(path string, data object) error {
		body, err := json.Marshal(data)
		if err != nil {
			return err
		}
		res, err := client.Post(path, "application/json", bytes.NewReader(body))
		if err != nil {
			return err
		}
		defer res.Body.Close()
		if res.StatusCode/100 != 2 {
			return fmt.Errorf("Unleash %s: %s", path, res.Status)
		}
		return nil
	}
	for name, on := range flags {
		path := base + "/" + url.PathEscape(name)
		res, err := client.Get(path)
		if err != nil {
			return err
		}
		fresh := res.StatusCode == 404
		if fresh {
			res.Body.Close()
			if err = post(base, object{"name": name, "type": "release"}); err != nil {
				return err
			}
			res, err = client.Get(path)
			if err != nil {
				return err
			}
		}
		if res.StatusCode/100 != 2 {
			res.Body.Close()
			return fmt.Errorf("Unleash %s: %s", name, res.Status)
		}
		var flag struct {
			Environments []struct {
				Name       string
				Enabled    bool
				Strategies []object
			}
		}
		err = json.NewDecoder(res.Body).Decode(&flag)
		res.Body.Close()
		if err != nil {
			return err
		}
		dev := path + "/environments/development/"
		for _, e := range flag.Environments {
			if e.Name == "development" && !e.Enabled && len(e.Strategies) == 0 {
				if err = post(dev+"strategies", object{"name": "default", "parameters": object{}}); err != nil {
					return err
				}
			}
		}
		if fresh && on {
			if err = post(dev+"on", nil); err != nil {
				return err
			}
		}
	}
	return nil
}
