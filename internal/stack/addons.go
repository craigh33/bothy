package stack

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/craigh33/bothy/deployments"
	"github.com/craigh33/bothy/internal/command"
	"github.com/craigh33/bothy/internal/config"
	"github.com/craigh33/bothy/internal/ministack"
	"github.com/craigh33/bothy/internal/postgres"
	"github.com/craigh33/bothy/internal/unleash"
)

// Addon applies a named infrastructure step to the selected cluster.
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
			existing, err := command.Output(s.Kube("get", "namespace", s.Namespace, "--ignore-not-found", "-o", "name"))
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
		if err = command.Run(cmd); err != nil {
			return err
		}
		return command.Run(s.Kube("wait", "--for=jsonpath={.status.phase}=Active", "namespace/"+s.Namespace, "--timeout=60s"))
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
			if err := command.Run(exec.Command("kubectl", append([]string{"--context", s.Context}, args...)...)); err != nil {
				return err
			}
		}
		return nil
	case "secrets":
		for id, path := range s.Plan.Secrets {
			data, err := s.Kube("create", "secret", "generic", id, "--from-env-file="+path, "--dry-run=client", "-o", "json").
				Output()
			if err != nil {
				return err
			}
			seal := exec.Command(
				"kubeseal",
				"--context",
				s.Context,
				"--format",
				"yaml",
				"--scope",
				"strict",
				"--controller-name",
				controller,
				"--controller-namespace",
				namespace,
			)
			seal.Stdin = bytes.NewReader(data)
			seal.Stderr = os.Stderr
			sealed, err := seal.Output()
			if err != nil {
				return err
			}
			apply := s.Kube("apply", "-f", "-")
			apply.Stdin = bytes.NewReader(sealed)
			if err = command.Run(apply); err != nil {
				return err
			}
			if err = command.Run(s.Kube("wait", "--for=condition=Synced", "sealedsecret/"+id, "--timeout=60s")); err != nil {
				return err
			}
		}
		return nil
	case "inotify":
		nodes, err := s.Nodes()
		if err != nil {
			return err
		}
		for _, n := range nodes {
			value, err := command.Output(s.Node(n, "sysctl", "-n", "fs.inotify.max_user_instances"))
			if err != nil {
				return err
			}
			count, err := strconv.Atoi(value)
			if err != nil {
				return err
			}
			if count < 512 {
				if err = command.Run(s.Node(n, "sysctl", "-w", "fs.inotify.max_user_instances=512")); err != nil {
					return err
				}
			}
		}
		return nil
	case "aws-services", "lambdas":
		return ministack.Apply(&s.Target, s.Plan.AWS, s.Plan.Functions, name)
	case "restore", "seed", "api-keys":
		db := os.Getenv("POSTGRES_DATABASE")
		if db == "" {
			db = "postgres"
		}
		return postgres.Run(&s.Target, "postgres", name, db, os.Getenv("POSTGRES_DUMP"), os.Getenv("SEED_FILE"), true)
	case "databases", "unleash":
		dbs := s.Plan.Databases
		if name == "unleash" {
			dbs = []string{"unleash"}
		}
		if err := command.Run(s.Kube("rollout", "status", "deployment/postgres", "--timeout=180s")); err != nil {
			return err
		}
		for _, db := range dbs {
			cmd := s.Kube(
				"exec",
				"-i",
				"deployment/postgres",
				"--",
				"psql",
				"-U",
				"postgres",
				"-d",
				"postgres",
				"-v",
				"ON_ERROR_STOP=1",
				"--set=db="+db,
			)
			cmd.Stdin = strings.NewReader(
				`SELECT format('CREATE DATABASE %I', :'db') WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = :'db') \gexec` + "\n",
			)
			if err := command.Run(cmd); err != nil {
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
	if (name == "postgres" || slices.Contains(s.Plan.Presets, name)) && config.Services[name].Secret != "" {
		secrets := []string{config.Services[name].Secret}
		if name == "mysql" {
			secrets = append(secrets, "bothy-mysql-root")
		}
		for _, secret := range secrets {
			existing, err := command.Output(s.Kube("get", "secret", secret, "--ignore-not-found", "-o", "name"))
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
			data, err := json.Marshal(
				object{"apiVersion": "v1", "kind": "Secret", "metadata": object{"name": secret}, "stringData": fields},
			)
			if err != nil {
				return err
			}
			cmd := s.Kube("create", "-f", "-")
			cmd.Stdin = bytes.NewReader(data)
			if err = command.Run(cmd); err != nil {
				return err
			}
		}
	}
	if slices.Contains([]string{"postgres", "valkey", "ministack"}, name) {
		if err := command.Run(
			s.Kube("apply", "-f", filepath.Join(s.Root, deployments.LocalOverlay, name, "resources/pvc.yaml")),
		); err != nil {
			return err
		}
	}
	if err := command.Run(s.Kube("apply", "-k", filepath.Join(s.Out, "addons", name))); err != nil {
		return err
	}
	timeout := "--timeout=300s"
	if name == "lgtm" {
		timeout = "--timeout=900s"
	}
	if err := command.Run(s.Kube("rollout", "status", "deployment/"+name, timeout)); err != nil {
		return err
	}
	if name == "lgtm" {
		if err := command.Run(s.Kube("rollout", "status", "deployment/alloy", "--timeout=180s")); err != nil {
			return err
		}
		if slices.Contains(s.Plan.Addons, "ministack") {
			return command.Run(s.Kube("rollout", "status", "daemonset/vector", "--timeout=180s"))
		}
	}
	if name == "unleash" && len(s.Plan.Flags) > 0 {
		endpoint, stop, err := s.Tunnel(name, "4242")
		if err != nil {
			return err
		}
		defer stop()
		return unleash.Seed(endpoint, s.Plan.Flags)
	}
	return nil
}
