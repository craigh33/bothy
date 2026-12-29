package config

func mongoService() Service {
	return Service{
		Description: "MongoDB 8.0 replica set (managed local clusters)",
		Image:       "mongo:8.0@sha256:409c6c0c62512e19f2b24460e17d5114ed147d555ef4b782d72c902cb816c81c",
		Ports:       []Port{{Port: mongoPort, Local: mongoPort}},
		Secret:      MongoSecretName,
		DataDir:     "/data/db",
		SecretKeys:  map[string]string{MongoURI: MongoURI},
	}
}

// The official image creates the administrator on a temporary loopback server.
// Wait for the replica-set process before initiating or creating the application user.
const mongoStart = `
const read = name => require("fs").readFileSync("/etc/bothy/" + name, "utf8")
const hello = db.hello()
if (!hello.setName && !hello.isreplicaset) quit(1)
const admin = db.getSiblingDB("admin")
admin.auth("bootstrap", read("root"))
if (!hello.setName) {
  admin.runCommand({replSetInitiate: {_id: "bothy", members: [{_id: 0, host: "mongodb:27017"}]}})
  quit(1)
}
if (hello.setName !== "bothy" || !hello.isWritablePrimary) quit(1)
const app = db.getSiblingDB("app")
if (!app.getUser("bothy")) {
  app.createUser({user: "bothy", pwd: read("password"), roles: ["readWrite"]})
}
quit(0)`

const mongoReady = `
const hello = db.hello()
if (hello.setName !== "bothy" || !hello.isWritablePrimary) quit(1)
const app = db.getSiblingDB("app")
app.auth("bothy", require("fs").readFileSync("/etc/bothy/password", "utf8"))
app.getCollection("bothy_health").findOne({})
quit(0)`

func (p *Project) configureMongoDB(volumes, mounts []object) ([]object, []object) {
	const (
		bootstrap = "bootstrap"
		private   = "private"
		keyPath   = "/run/bothy/keyfile"
	)
	volumes = append(volumes,
		object{nameField: private, "emptyDir": object{"medium": "Memory"}},
		object{nameField: bootstrap, "projected": object{"sources": []object{
			{secretField: object{nameField: MongoAdminSecret}},
			{
				secretField: object{
					nameField: MongoSecretName,
					"items":   []object{{keyField: "password", "path": "password"}},
				},
			},
		}}},
	)
	key := object{nameField: private, mountPathField: "/run/bothy"}
	files := object{nameField: bootstrap, mountPathField: "/etc/bothy", "readOnly": true}
	// The member must resolve its advertised address before the Service is ready.
	p.Pod["hostname"] = MongoDB
	p.Pod["automountServiceAccountToken"] = false
	p.Pod["initContainers"] = []object{{
		nameField: "prepare-key", "image": MongoDB,
		commandField:   []string{"install", "-m", "0400", "-o", MongoDB, "-g", MongoDB, "/etc/bothy/keyfile", keyPath},
		"volumeMounts": []object{files, key},
	}}
	p.Env = map[string]string{ // #nosec G101 -- Path to the mounted password file.
		"MONGO_INITDB_ROOT_USERNAME":      bootstrap,
		"MONGO_INITDB_ROOT_PASSWORD_FILE": "/etc/bothy/root",
	}
	p.Container["args"] = []string{"mongod", "--replSet", "bothy", "--keyFile", keyPath, "--bind_ip_all"}
	probe := func(script string, period, failures int) object {
		return object{
			execField:   object{commandField: []string{"mongosh", "--quiet", "--norc", "--eval", script}},
			probePeriod: period, probeTimeout: 10, "failureThreshold": failures,
		}
	}
	p.Container["startupProbe"] = probe(mongoStart, 5, 30)
	p.Container["readinessProbe"] = probe(mongoReady, 15, 3)
	return volumes, append(mounts, files, key)
}
