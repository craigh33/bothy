package config

import (
	"fmt"
	"maps"
	"slices"
)

// Built-in service names used by configuration and deployment.
const (
	Postgres  = "postgres"
	MongoDB   = "mongodb"
	Valkey    = "valkey"
	LGTM      = "lgtm"
	Unleash   = "unleash"
	Ministack = "ministack"
)

const (
	mailpit        = "mailpit"
	rabbitmq       = "rabbitmq"
	mysql          = "mysql"
	postgis        = "postgis"
	kafka          = "kafka"
	nameField      = "name"
	keyField       = "key"
	dataVolume     = "data"
	pgUser         = "PGUSER"
	pgPassword     = "PGPASSWORD"
	mysqlUser      = "MYSQL_USER"
	mysqlPassword  = "MYSQL_PASSWORD"
	mysqlDatabase  = "MYSQL_DATABASE"
	probeDelay     = "initialDelaySeconds"
	probePeriod    = "periodSeconds"
	probeTimeout   = "timeoutSeconds"
	mountPathField = "mountPath"
	execField      = "exec"
	commandField   = "command"
	secretField    = "secret"
)

const (
	postgresPort         = 5432
	redisPort            = 6379
	grafanaPort          = 3000
	otlpGRPCPort         = 4317
	otlpHTTPPort         = 4318
	unleashPort          = 4242
	smtpPort             = 1025
	inboxPort            = 8025
	natsPort             = 4222
	mysqlPort            = 3306
	mongoPort            = 27017
	amqpPort             = 5672
	rabbitManagementPort = 15672
	kafkaPort            = 9092
	kafkaHostPort        = 29092
)

// Secret names and keys shared by add-on provisioning and workload references.
const (
	MySQLSecretName    = "bothy-mysql"             // #nosec G101 -- Kubernetes resource name. The password is generated at deployment.
	MongoSecretName    = "bothy-mongodb"           // #nosec G101 -- Kubernetes resource name.
	MongoAdminSecret   = "bothy-mongodb-bootstrap" // #nosec G101 -- Kubernetes resource name.
	MongoURI           = "MONGODB_URI"
	PostGISPasswordKey = "POSTGRES_PASSWORD" // #nosec G101 -- Key in the generated PostGIS secret.
)

// WebPorts lists browser endpoints on built-in services.
func WebPorts() map[string]int {
	return map[string]int{
		LGTM:     grafanaPort,
		Unleash:  unleashPort,
		mailpit:  inboxPort,
		rabbitmq: rabbitManagementPort,
	}
}

// Service describes a built-in service and the settings it exposes to projects.
type Service struct {
	Provider    string            `json:"provider,omitempty"`
	Image       string            `json:"image,omitempty"`
	Ports       []Port            `json:"ports"`
	Description string            `json:"description"`
	Secret      string            `json:"secret,omitempty"`
	Env         map[string]string `json:"env,omitempty"`
	SecretKeys  map[string]string `json:"secretKeys,omitempty"`
	DataDir     string            `json:"-"`

	command []string
}

// Services returns a new catalog of service defaults for this configuration.
func Services() map[string]Service {
	services := map[string]Service{
		Postgres: {
			Description: "PostgreSQL",
			Ports:       []Port{{Port: postgresPort, Local: postgresPort}},
			Secret:      "bothy-database",
			Env:         map[string]string{"PGHOST": Postgres, "PGPORT": "5432"},
			SecretKeys:  map[string]string{pgUser: pgUser, pgPassword: pgPassword},
		},
		Valkey: {
			Description: "Persistent cache",
			Ports:       []Port{{Port: redisPort, Local: redisPort}},
			Env:         map[string]string{"VALKEY_HOST": Valkey, "VALKEY_PORT": "6379"},
		},
		LGTM: {
			Description: "Grafana, logs, traces and metrics",
			Ports: []Port{
				{Port: grafanaPort, Local: grafanaPort},
				{Port: otlpGRPCPort, Local: otlpGRPCPort},
				{Port: otlpHTTPPort, Local: otlpHTTPPort},
			},
			Env: map[string]string{
				"OTEL_EXPORTER_OTLP_ENDPOINT": "http://lgtm:4318",
				"OTEL_EXPORTER_OTLP_PROTOCOL": "http/protobuf",
			},
		},
		Unleash: {
			Description: "Feature flags",
			Ports:       []Port{{Port: unleashPort, Local: unleashPort}},
			Env:         map[string]string{"UNLEASH_URL": "http://unleash:4242/api"},
		},
		mailpit: {
			Description: "SMTP and inbox",
			Image:       "axllent/mailpit:v1.27.0",
			Ports:       []Port{{Port: smtpPort}, {Port: inboxPort, Local: inboxPort}},
			Env:         map[string]string{"SMTP_HOST": mailpit, "SMTP_PORT": "1025"},
		},
		"nats": {
			Description: "Messaging",
			Image:       "nats:2.11-alpine",
			Ports:       []Port{{Port: natsPort, Local: natsPort}},
			Env:         map[string]string{"NATS_URL": "nats://nats:4222"},
		},
		"redis": {
			Description: "Disposable cache",
			Image:       "redis:7.4-alpine",
			Ports:       []Port{{Port: redisPort, Local: redisPort}},
			Env:         map[string]string{"REDIS_HOST": "redis", "REDIS_PORT": "6379"},
		},
		MongoDB: mongoService(),
		mysql: {
			Description: "MySQL 8.4",
			Image:       "mysql:8.4@sha256:40cbe63f35f4ebcf8261d4bf3eceabce8a7d0043fef38b36315206a0c91a60ea",
			Ports:       []Port{{Port: mysqlPort, Local: mysqlPort}},
			Secret:      MySQLSecretName,
			DataDir:     "/var/lib/mysql",
			Env:         map[string]string{"MYSQL_HOST": mysql, "MYSQL_PORT": "3306"},
			SecretKeys: map[string]string{
				mysqlUser:     mysqlUser,
				mysqlPassword: mysqlPassword,
				mysqlDatabase: mysqlDatabase,
			},
		},
		postgis: {
			Description: "PostgreSQL 16 with PostGIS",
			Image:       "imresamu/postgis:16-3.5-alpine@sha256:367f65cee655c1cc7ac2ed17b0c77ca516ab8634c53698eda4a799f23a575e89",
			Ports:       []Port{{Port: postgresPort, Local: postgresPort}},
			Secret:      "bothy-postgis",
			DataDir:     "/var/lib/postgresql/data",
			Env:         map[string]string{"PGHOST": postgis, "PGPORT": "5432"},
			SecretKeys: map[string]string{
				"PGDATABASE": "POSTGRES_DB",
				pgUser:       "POSTGRES_USER",
				pgPassword:   PostGISPasswordKey,
			},
		},
		rabbitmq: {
			Description: "AMQP and management UI",
			Image:       "rabbitmq:4-management-alpine@sha256:6d46b6db6905068152b2930d3301ec7a8ab5ed4b287e2c8f57f23c86a338cd5a",
			Ports: []Port{
				{Port: amqpPort, Local: amqpPort},
				{Port: rabbitManagementPort, Local: rabbitManagementPort},
			},
			Secret: "bothy-rabbitmq",
			Env:    map[string]string{"RABBITMQ_HOST": rabbitmq, "RABBITMQ_PORT": "5672"},
			SecretKeys: map[string]string{
				"RABBITMQ_USER":     "RABBITMQ_DEFAULT_USER",
				"RABBITMQ_PASSWORD": "RABBITMQ_DEFAULT_PASS",
			},
		},
		kafka: {
			Description: "Single broker with KRaft",
			Image:       "apache/kafka:4.4.0@sha256:833b867a9585a141da455dc2b57431c65cbccb27f11c91f694444cca9f777e0f",
			Ports:       []Port{{Port: kafkaPort}, {Port: kafkaHostPort, Local: kafkaPort}},
			Env:         map[string]string{"KAFKA_BOOTSTRAP_SERVERS": "kafka:9092"},
		},
	}
	maps.Copy(services, cloudServices())
	return services
}

func (s Service) managed(name string) bool {
	return s.Secret != "" || name == kafka || len(s.command) > 0
}

// Configure applies the built-in service settings to a managed add-on.
func (s Service) Configure(name string, p *Project) {
	if !s.managed(name) {
		return
	}
	p.Pod = object{"enableServiceLinks": false}
	p.Container = object{
		"readinessProbe": object{"tcpSocket": object{"port": s.Ports[0].Port}, probeDelay: 5, probePeriod: 2},
	}
	if len(s.command) > 0 {
		p.Container[commandField] = s.command
	}
	if s.Secret != "" && name != mysql && name != MongoDB {
		p.Container["envFrom"] = []object{{"secretRef": object{nameField: s.Secret}}}
	}
	var volumes, mounts []object
	if s.DataDir != "" {
		volumes = append(
			volumes,
			object{nameField: dataVolume, "persistentVolumeClaim": object{"claimName": name + "-data"}},
		)
		mounts = append(mounts, object{nameField: dataVolume, mountPathField: s.DataDir, "subPath": dataVolume})
	}
	switch name {
	case MongoDB:
		volumes, mounts = p.configureMongoDB(volumes, mounts)
	case mysql:
		var env []any
		for _, key := range []string{mysqlDatabase, mysqlUser, mysqlPassword, "MYSQL_ROOT_PASSWORD"} {
			secret := s.Secret
			if key == "MYSQL_ROOT_PASSWORD" {
				secret += "-root"
			}
			env = append(
				env,
				object{nameField: key, "valueFrom": object{"secretKeyRef": object{nameField: secret, keyField: key}}},
			)
		}
		p.Container["env"] = env
		volumes = append(volumes,
			object{
				nameField: "client",
				secretField: object{
					"secretName": s.Secret,
					"items":      []object{{keyField: "client.cnf", "path": "client.cnf"}},
				},
			},
		)
		mounts = append(mounts,
			object{nameField: "client", mountPathField: "/etc/bothy", "readOnly": true},
		)
		p.Container["readinessProbe"] = object{
			execField: object{
				commandField: []string{
					mysql,
					"--defaults-extra-file=/etc/bothy/client.cnf",
					"--host=127.0.0.1",
					"--database=app",
					"--execute=SELECT 1",
				},
			},
			probeDelay:   5,
			probePeriod:  5,
			probeTimeout: 3,
		}
		p.Env = map[string]string{"MYSQL_ROOT_HOST": "localhost"}
	case postgis:
		p.Env = map[string]string{"PGDATA": s.DataDir + "/pgdata"}
		p.Container["readinessProbe"] = object{
			execField: object{
				commandField: []string{
					"psql",
					"-h",
					"127.0.0.1",
					"-U",
					Postgres,
					"-d",
					"app",
					"-c",
					"SELECT postgis_version()",
				},
			},
			probeDelay:   5,
			probePeriod:  5,
			probeTimeout: 3,
		}
	case kafka:
		p.configureKafka()
	case pubsub:
		p.Env = map[string]string{
			"CLOUDSDK_CORE_DISABLE_USAGE_REPORTING":           "true",
			"CLOUDSDK_COMPONENT_MANAGER_DISABLE_UPDATE_CHECK": "true",
		}
	}
	if len(volumes) > 0 {
		p.Pod["volumes"] = volumes
		p.Container["volumeMounts"] = mounts
	}
}

func (p *Project) configureKafka() {
	p.Ports = slices.DeleteFunc(
		p.Ports,
		func(port Port) bool { return port.Port == kafkaHostPort && port.Local == 0 },
	)
	p.Env = map[string]string{
		"KAFKA_NODE_ID": "1", "KAFKA_PROCESS_ROLES": "broker,controller",
		"KAFKA_CONTROLLER_QUORUM_VOTERS":         "1@127.0.0.1:9093",
		"KAFKA_CONTROLLER_LISTENER_NAMES":        "CONTROLLER",
		"KAFKA_LISTENER_SECURITY_PROTOCOL_MAP":   "CONTROLLER:PLAINTEXT,INTERNAL:PLAINTEXT,HOST:PLAINTEXT",
		"KAFKA_INTER_BROKER_LISTENER_NAME":       "INTERNAL",
		"KAFKA_LISTENERS":                        "INTERNAL://:9092,CONTROLLER://127.0.0.1:9093",
		"KAFKA_ADVERTISED_LISTENERS":             "INTERNAL://kafka:9092",
		"KAFKA_OFFSETS_TOPIC_REPLICATION_FACTOR": "1", "KAFKA_TRANSACTION_STATE_LOG_REPLICATION_FACTOR": "1",
		"KAFKA_TRANSACTION_STATE_LOG_MIN_ISR": "1", "KAFKA_GROUP_INITIAL_REBALANCE_DELAY_MS": "0",
		"KAFKA_HEAP_OPTS": "-Xms128m -Xmx384m",
	}
	for _, port := range p.Ports {
		if port.Port == kafkaHostPort && port.Local > 0 {
			p.Env["KAFKA_LISTENERS"] += ",HOST://:29092"
			p.Env["KAFKA_ADVERTISED_LISTENERS"] += fmt.Sprintf(",HOST://127.0.0.1:%d", port.Local)
		}
	}
}
