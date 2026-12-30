package stack

import (
	"bytes"
	"context"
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

	"github.com/craigh33/bothy/internal/addons/mongodb"
	"github.com/craigh33/bothy/internal/addons/postgres"
	"github.com/craigh33/bothy/internal/addons/unleash"
	"github.com/craigh33/bothy/internal/cloud/emulator"
	"github.com/craigh33/bothy/internal/cloud/ministack"
	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/deploy/manifest"
	"github.com/craigh33/bothy/internal/project/config"
)

// Addon applies a named infrastructure step to the selected cluster.
func (s *Stack) Addon(name string) error {
	switch name {
	case namespaceField:
		return s.ensureNamespace()
	case "sealed-secrets", "secrets":
		controller := os.Getenv("SEALED_SECRETS_CONTROLLER_NAME")
		if controller == "" {
			controller = "sealed-secrets-controller"
		}
		namespace := os.Getenv("SEALED_SECRETS_NAMESPACE")
		if namespace == "" {
			namespace = "kube-system"
		}

		ctx := context.Background()
		if name == "sealed-secrets" {
			return s.installController(ctx, namespace, controller)
		}
		return s.sealSecrets(ctx, namespace, controller)
	case "inotify":
		return s.ensureInotify()
	case "aws-services", "lambdas":
		return ministack.Apply(&s.Target, s.Plan.AWS, s.Plan.Functions, name)
	case "restore", "seed", "api-keys":
		db := os.Getenv("POSTGRES_DATABASE")
		if db == "" {
			db = config.Postgres
		}
		sql := os.Getenv("SEED_FILE")
		if name == "restore" {
			sql = os.Getenv("POST_RESTORE_SQL")
		}
		return postgres.Run(&s.Target, config.Postgres, name, db, os.Getenv("POSTGRES_DUMP"), sql, true)
	case "databases":
		return s.ensureDatabases(s.Plan.Databases)
	case config.Unleash:
		if err := s.ensureDatabases([]string{config.Unleash}); err != nil {
			return err
		}
	case config.Postgres, config.LGTM, config.Valkey, config.Ministack:
	default:
		if !slices.Contains(s.Plan.Extensions, name) {
			return fmt.Errorf("unknown add-on %s", name)
		}
	}

	if name == config.Postgres || slices.Contains(s.Plan.Presets, name) {
		if err := s.ensureServiceSecrets(name); err != nil {
			return err
		}
	}
	return s.deployAddon(name)
}

func (s *Stack) ensureNamespace() error {
	if s.Attempt.ID != "" {
		return s.CreateAttempt()
	}
	meta := object{nameField: s.Namespace}
	verb := "apply"
	if s.Owner != "" {
		const fields = `jsonpath={.metadata.name}{" "}{.metadata.labels.bothy\.dev/checkout}`
		existing, err := s.Commands.Output(s.Kube("get", "namespace", s.Namespace, "--ignore-not-found", "-o", fields))
		if err != nil {
			return err
		}
		_, checkout, _ := strings.Cut(existing, " ")
		if checkout != "" && checkout != s.CheckoutID {
			return fmt.Errorf(
				"namespace %s has retained data from another checkout, use a new environment with -e",
				s.Namespace,
			)
		}
		if existing != "" {
			return s.Verify()
		}
		labels := object{"bothy.dev/workspace": s.Owner}
		if s.CheckoutID != "" {
			labels["bothy.dev/checkout"] = s.CheckoutID
		}
		meta["labels"] = labels
		verb = "create"
	}
	b, err := json.Marshal(object{apiVersionField: "v1", kindField: "Namespace", metadataField: meta})
	if err != nil {
		return err
	}
	cmd := s.Kube(verb, "-f", "-")
	cmd.Stdin = bytes.NewReader(b)
	if err = s.Commands.Run(cmd); err != nil {
		return err
	}
	return s.Commands.Run(
		s.Kube("wait", "--for=jsonpath={.status.phase}=Active", "namespace/"+s.Namespace, "--timeout=60s"),
	)
}

func (s *Stack) installController(ctx context.Context, namespace, controller string) error {
	version := os.Getenv("SEALED_SECRETS_VERSION")
	if version == "" {
		version = "v0.28.0"
	}
	path := os.Getenv("SEALED_SECRETS_URL")
	if path == "" {
		path = "https://github.com/bitnami-labs/sealed-secrets/releases/download/" + version + "/controller.yaml"
	}
	for _, args := range [][]string{{"apply", "-f", path}, {"wait", "--for=condition=Established", "crd/sealedsecrets.bitnami.com", "--timeout=180s"}, {"-n", namespace, "rollout", "status", "deployment/" + controller, "--timeout=240s"}} {
		cmd := exec.CommandContext(ctx, "kubectl")
		cmd.Args = append(cmd.Args, "--context", s.Context)
		cmd.Args = append(cmd.Args, args...)
		if err := s.Commands.Run(cmd); err != nil {
			return err
		}
	}
	return nil
}

func (s *Stack) sealSecrets(ctx context.Context, namespace, controller string) error {
	for id, path := range s.Plan.Secrets {
		data, err := s.Kube("create", "secret", "generic", id, "--from-env-file="+path, "--dry-run=client", "-o", "json").
			Output()
		if err != nil {
			return err
		}
		seal := exec.CommandContext(ctx, "kubeseal")
		seal.Args = append(seal.Args,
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
		if err = s.Commands.Run(apply); err != nil {
			return err
		}
		if err = s.Commands.Run(
			s.Kube("wait", "--for=condition=Synced", "sealedsecret/"+id, "--timeout=60s"),
		); err != nil {
			return err
		}
	}
	return nil
}

func (s *Stack) ensureInotify() error {
	const minimumInstances = 512
	nodes, err := s.Nodes()
	if err != nil {
		return err
	}
	for _, n := range nodes {
		value, err := s.Commands.Output(s.Node(n, "sysctl", "-n", "fs.inotify.max_user_instances"))
		if err != nil {
			return err
		}
		count, err := strconv.Atoi(value)
		if err != nil {
			return err
		}
		if count < minimumInstances {
			if err = s.Commands.Run(
				s.Node(n, "sysctl", "-w", "fs.inotify.max_user_instances="+strconv.Itoa(minimumInstances)),
			); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Stack) ensureDatabases(dbs []string) error {
	if err := s.Commands.Run(s.Kube("rollout", "status", "deployment/postgres", "--timeout=180s")); err != nil {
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
			config.Postgres,
			"-d",
			config.Postgres,
			"-v",
			"ON_ERROR_STOP=1",
			"--set=db="+db,
		)
		cmd.Stdin = strings.NewReader(
			`SELECT format('CREATE DATABASE %I', :'db') WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = :'db') \gexec` + "\n",
		)
		if err := s.Commands.Run(cmd); err != nil {
			return err
		}
	}

	return nil
}

func (s *Stack) ensureServiceSecrets(name string) error {
	if name == config.MongoDB {
		return mongodb.Provision(&s.Target)
	}
	secretName := config.Services()[name].Secret
	if secretName == "" {
		return nil
	}
	secrets := []string{secretName}
	if name == "mysql" {
		secrets = append(secrets, "bothy-mysql-root")
	}
	for _, secret := range secrets {
		existing, err := s.Commands.Output(s.Kube("get", "secret", secret, "--ignore-not-found", "-o", "name"))
		if err != nil {
			return err
		}
		if existing != "" {
			continue
		}
		const passwordBytes = 36
		password := make([]byte, passwordBytes)
		if _, err = rand.Read(password); err != nil {
			return err
		}
		value := base64.RawURLEncoding.EncodeToString(password)
		const defaultDatabase = "app"
		var fields map[string]string
		switch secret {
		case "bothy-database":
			fields = map[string]string{"PGUSER": config.Postgres, "PGPASSWORD": value}
		case "bothy-postgis":
			fields = map[string]string{
				"POSTGRES_USER":           config.Postgres,
				"POSTGRES_DB":             defaultDatabase,
				config.PostGISPasswordKey: value,
			}
		case config.MySQLSecretName:
			fields = map[string]string{
				"MYSQL_USER":     "bothy",
				"MYSQL_DATABASE": defaultDatabase,
				"MYSQL_PASSWORD": value,
				"client.cnf":     "[client]\nuser=bothy\npassword=" + value + "\n"}
		case "bothy-mysql-root":
			fields = map[string]string{"MYSQL_ROOT_PASSWORD": value}
		case config.AzuriteSecretName:
			key := base64.StdEncoding.EncodeToString(password)
			fields = map[string]string{
				"AZURITE_ACCOUNTS": "bothylocal:" + key,
				config.AzureConnectionString: "DefaultEndpointsProtocol=http;AccountName=bothylocal;AccountKey=" + key +
					";BlobEndpoint=http://azurite:10000/bothylocal;QueueEndpoint=http://azurite:10001/bothylocal" +
					";TableEndpoint=http://azurite:10002/bothylocal",
			}
		case "bothy-rabbitmq":
			fields = map[string]string{"RABBITMQ_DEFAULT_USER": "bothy", "RABBITMQ_DEFAULT_PASS": value}
		default:
			return fmt.Errorf("unknown add-on secret %s", secret)
		}
		data, err := json.Marshal(
			object{
				apiVersionField: "v1",
				kindField:       "Secret",
				metadataField:   object{nameField: secret},
				"stringData":    fields,
			},
		)
		if err != nil {
			return err
		}
		cmd := s.Kube("create", "-f", "-")
		cmd.Stdin = bytes.NewReader(data)
		if err = s.Commands.Run(cmd); err != nil {
			return err
		}
	}
	return nil
}

const postgres16Overlay = ".postgres-16"

func (s *Stack) deployAddon(name string) error {
	overlay := name
	switch name {
	case config.Postgres:
		var err error
		overlay, err = postgres.Volume(&s.Target, config.Postgres, postgres16Overlay)
		if err != nil {
			return err
		}
	case config.Valkey, config.Ministack:
		pvc, err := manifest.Claim(s.Root, name, s.Backend == cluster.Existing)
		if err != nil {
			return err
		}
		data, err := json.Marshal(pvc)
		if err != nil {
			return err
		}
		cmd := s.Kube("apply", "-f", "-")
		cmd.Stdin = bytes.NewReader(data)
		if err = s.Commands.Run(cmd); err != nil {
			return err
		}
	}
	if err := s.Commands.Run(s.Kube("apply", "-k", filepath.Join(s.Out, "addons", overlay))); err != nil {
		return err
	}
	if name == config.LGTM {
		return s.waitForObservability()
	}
	if err := s.Commands.Run(s.Kube("rollout", "status", "deployment/"+name, "--timeout=300s")); err != nil {
		return err
	}
	if r := s.Plan.Resources[name]; r != nil && slices.Contains(s.Plan.Presets, name) {
		return emulator.Provision(&s.Target, name, *r)
	}
	if name == config.Unleash && len(s.Plan.Flags) > 0 {
		endpoint, stop, err := s.Tunnel(name, "4242")
		if err != nil {
			return err
		}
		defer stop()
		return unleash.Seed(endpoint, s.Plan.Flags)
	}
	return nil
}

func (s *Stack) waitForObservability() error {
	if err := s.Commands.Run(s.Kube("rollout", "status", "deployment/"+config.LGTM, "--timeout=900s")); err != nil {
		return err
	}
	if err := s.Commands.Run(s.Kube("rollout", "status", "deployment/alloy", "--timeout=180s")); err != nil {
		return err
	}
	if slices.Contains(s.Plan.Addons, config.Ministack) {
		return s.Commands.Run(s.Kube("rollout", "status", "daemonset/vector", "--timeout=180s"))
	}
	return nil
}
