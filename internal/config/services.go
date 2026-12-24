package config

import (
	"fmt"
	"slices"
)

// Service describes a built-in service and the settings it exposes to projects.
type Service struct {
	Image       string            `json:"image,omitempty"`
	Ports       []Port            `json:"ports"`
	Description string            `json:"description"`
	Secret      string            `json:"secret,omitempty"`
	Env         map[string]string `json:"env,omitempty"`
	SecretKeys  map[string]string `json:"secretKeys,omitempty"`
	DataDir     string            `json:"-"`
}

// Services is the catalog shared by the CLI, configuration resolver and renderer.
var Services = map[string]Service{
	"postgres": {
		Description: "PostgreSQL",
		Ports:       []Port{{Port: 5432, Local: 5432}},
		Secret:      "bothy-database",
		Env:         map[string]string{"PGHOST": "postgres", "PGPORT": "5432"},
		SecretKeys:  map[string]string{"PGUSER": "PGUSER", "PGPASSWORD": "PGPASSWORD"},
	},
	"valkey": {
		Description: "Persistent cache",
		Ports:       []Port{{Port: 6379, Local: 6379}},
		Env:         map[string]string{"VALKEY_HOST": "valkey", "VALKEY_PORT": "6379"},
	},
	"ministack": {
		Description: "Local AWS services",
		Ports:       []Port{{Port: 4566, Local: 4566}},
		Env:         map[string]string{"AWS_ENDPOINT_URL": "http://ministack:4566"},
	},
	"lgtm": {
		Description: "Grafana, logs, traces and metrics",
		Ports:       []Port{{Port: 3000, Local: 3000}, {Port: 4317, Local: 4317}, {Port: 4318, Local: 4318}},
		Env: map[string]string{
			"OTEL_EXPORTER_OTLP_ENDPOINT": "http://lgtm:4318",
			"OTEL_EXPORTER_OTLP_PROTOCOL": "http/protobuf",
		},
	},
	"unleash": {
		Description: "Feature flags",
		Ports:       []Port{{Port: 4242, Local: 4242}},
		Env:         map[string]string{"UNLEASH_URL": "http://unleash:4242/api"},
	},
	"mailpit": {
		Description: "SMTP and inbox",
		Image:       "axllent/mailpit:v1.27.0",
		Ports:       []Port{{Port: 1025}, {Port: 8025, Local: 8025}},
		Env:         map[string]string{"SMTP_HOST": "mailpit", "SMTP_PORT": "1025"},
	},
	"nats": {
		Description: "Messaging",
		Image:       "nats:2.11-alpine",
		Ports:       []Port{{Port: 4222, Local: 4222}},
		Env:         map[string]string{"NATS_URL": "nats://nats:4222"},
	},
	"redis": {
		Description: "Disposable cache",
		Image:       "redis:7.4-alpine",
		Ports:       []Port{{Port: 6379, Local: 6379}},
		Env:         map[string]string{"REDIS_HOST": "redis", "REDIS_PORT": "6379"},
	},
	"mysql": {
		Description: "MySQL 8.4",
		Image:       "mysql:8.4@sha256:40cbe63f35f4ebcf8261d4bf3eceabce8a7d0043fef38b36315206a0c91a60ea",
		Ports:       []Port{{Port: 3306, Local: 3306}},
		Secret:      "bothy-mysql",
		DataDir:     "/var/lib/mysql",
		Env:         map[string]string{"MYSQL_HOST": "mysql", "MYSQL_PORT": "3306"},
		SecretKeys: map[string]string{
			"MYSQL_USER":     "MYSQL_USER",
			"MYSQL_PASSWORD": "MYSQL_PASSWORD",
			"MYSQL_DATABASE": "MYSQL_DATABASE",
		},
	},
	"postgis": {
		Description: "PostgreSQL 16 with PostGIS",
		Image:       "imresamu/postgis:16-3.5-alpine@sha256:367f65cee655c1cc7ac2ed17b0c77ca516ab8634c53698eda4a799f23a575e89",
		Ports:       []Port{{Port: 5432, Local: 5432}},
		Secret:      "bothy-postgis",
		DataDir:     "/var/lib/postgresql/data",
		Env:         map[string]string{"PGHOST": "postgis", "PGPORT": "5432"},
		SecretKeys: map[string]string{
			"PGDATABASE": "POSTGRES_DB",
			"PGUSER":     "POSTGRES_USER",
			"PGPASSWORD": "POSTGRES_PASSWORD",
		},
	},
	"rabbitmq": {
		Description: "AMQP and management UI",
		Image:       "rabbitmq:4-management-alpine@sha256:6d46b6db6905068152b2930d3301ec7a8ab5ed4b287e2c8f57f23c86a338cd5a",
		Ports:       []Port{{Port: 5672, Local: 5672}, {Port: 15672, Local: 15672}},
		Secret:      "bothy-rabbitmq",
		Env:         map[string]string{"RABBITMQ_HOST": "rabbitmq", "RABBITMQ_PORT": "5672"},
		SecretKeys: map[string]string{
			"RABBITMQ_USER":     "RABBITMQ_DEFAULT_USER",
			"RABBITMQ_PASSWORD": "RABBITMQ_DEFAULT_PASS",
		},
	},
	"kafka": {
		Description: "Single broker with KRaft",
		Image:       "apache/kafka:4.4.0@sha256:833b867a9585a141da455dc2b57431c65cbccb27f11c91f694444cca9f777e0f",
		Ports:       []Port{{Port: 9092}, {Port: 29092, Local: 9092}},
		Env:         map[string]string{"KAFKA_BOOTSTRAP_SERVERS": "kafka:9092"},
	},
}

// Configure applies the built-in service settings to a managed add-on.
func (s Service) Configure(name string, p *Project) {
	if s.Secret == "" && name != "kafka" {
		return
	}
	p.Pod = object{"enableServiceLinks": false}
	p.Container = object{
		"readinessProbe": object{"tcpSocket": object{"port": s.Ports[0].Port}, "initialDelaySeconds": 5, "periodSeconds": 2},
	}
	if s.Secret != "" && name != "mysql" {
		p.Container["envFrom"] = []object{{"secretRef": object{"name": s.Secret}}}
	}
	var volumes, mounts []object
	if s.DataDir != "" {
		volumes = append(volumes, object{"name": "data", "persistentVolumeClaim": object{"claimName": name + "-data"}})
		mounts = append(mounts, object{"name": "data", "mountPath": s.DataDir, "subPath": "data"})
	}
	switch name {
	case "mysql":
		var env []any
		for _, key := range []string{"MYSQL_DATABASE", "MYSQL_USER", "MYSQL_PASSWORD", "MYSQL_ROOT_PASSWORD"} {
			secret := s.Secret
			if key == "MYSQL_ROOT_PASSWORD" {
				secret += "-root"
			}
			env = append(env, object{"name": key, "valueFrom": object{"secretKeyRef": object{"name": secret, "key": key}}})
		}
		p.Container["env"] = env
		volumes = append(volumes,
			object{
				"name":   "client",
				"secret": object{"secretName": s.Secret, "items": []object{{"key": "client.cnf", "path": "client.cnf"}}},
			},
		)
		mounts = append(mounts,
			object{"name": "client", "mountPath": "/etc/bothy", "readOnly": true},
		)
		p.Container["readinessProbe"] = object{
			"exec": object{
				"command": []string{
					"mysql",
					"--defaults-extra-file=/etc/bothy/client.cnf",
					"--host=127.0.0.1",
					"--database=app",
					"--execute=SELECT 1",
				},
			},
			"initialDelaySeconds": 5,
			"periodSeconds":       5,
			"timeoutSeconds":      3,
		}
		p.Env = map[string]string{"MYSQL_ROOT_HOST": "localhost"}
	case "postgis":
		p.Env = map[string]string{"PGDATA": s.DataDir + "/pgdata"}
		p.Container["readinessProbe"] = object{
			"exec": object{
				"command": []string{
					"psql",
					"-h",
					"127.0.0.1",
					"-U",
					"postgres",
					"-d",
					"app",
					"-c",
					"SELECT postgis_version()",
				},
			},
			"initialDelaySeconds": 5,
			"periodSeconds":       5,
			"timeoutSeconds":      3,
		}
	case "kafka":
		p.Ports = slices.DeleteFunc(p.Ports, func(port Port) bool { return port.Port == 29092 && port.Local == 0 })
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
			if port.Port == 29092 && port.Local > 0 {
				p.Env["KAFKA_LISTENERS"] += ",HOST://:29092"
				p.Env["KAFKA_ADVERTISED_LISTENERS"] += fmt.Sprintf(",HOST://127.0.0.1:%d", port.Local)
			}
		}
	}
	if len(volumes) > 0 {
		p.Pod["volumes"] = volumes
		p.Container["volumeMounts"] = mounts
	}
}
