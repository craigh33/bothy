package config

const (
	listenHost    = "0.0.0.0"
	pubsub        = "pubsub"
	azurite       = "azurite"
	ministackPort = 4566
	gcsPort       = 4443
	pubsubPort    = 8085
	blobPort      = 10000
	queuePort     = 10001
	tablePort     = 10002
	pubsubProject = "bothy-local"
)

// AzuriteSecretName and AzureConnectionString identify the workspace connection string.
const (
	AzuriteSecretName     = "bothy-" + azurite
	AzureConnectionString = "AZURE_STORAGE_CONNECTION_STRING"
)

func cloudServices() map[string]Service {
	return map[string]Service{
		Ministack: {
			Provider:    "aws",
			Description: "Local AWS services",
			Ports:       []Port{{Port: ministackPort, Local: ministackPort}},
			Env:         map[string]string{"AWS_ENDPOINT_URL": "http://ministack:4566"},
		},
		"gcs": {
			Provider:    "gcp",
			Description: "Google Cloud Storage emulator",
			Image:       "fsouza/fake-gcs-server:1.56.1@sha256:797ce226d62f947c009dc40246b30cfb456b8473d8241407f9d6f2c04e4d69ef",
			Ports:       []Port{{Port: gcsPort, Local: gcsPort}},
			command: []string{
				"/bin/fake-gcs-server",
				"-host",
				listenHost,
				"-scheme",
				"http",
				"-port",
				"4443",
				"-backend",
				"memory",
				"-external-url",
				"http://gcs:4443",
			},
			Env: map[string]string{"STORAGE_EMULATOR_HOST": "http://gcs:4443"},
		},
		pubsub: {
			Provider:    "gcp",
			Description: "Google Cloud Pub/Sub emulator",
			Image:       "gcr.io/google.com/cloudsdktool/google-cloud-cli:596.0.2-emulators@sha256:a3c59aaecf004bc3f1d17fa32e2603480b443357886350aed6a7089ee9a6f836",
			Ports:       []Port{{Port: pubsubPort, Local: pubsubPort}},
			command: []string{
				"gcloud",
				"beta",
				"emulators",
				pubsub,
				"start",
				"--quiet",
				"--project=" + pubsubProject,
				"--host-port=" + listenHost + ":8085",
			},
			Env: map[string]string{"PUBSUB_EMULATOR_HOST": "pubsub:8085", "PUBSUB_PROJECT_ID": pubsubProject},
		},
		azurite: {
			Provider:    "azure",
			Description: "Azure Blob, Queue and Table Storage emulator",
			Image:       "mcr.microsoft.com/azure-storage/azurite:3.38.0@sha256:c26024d62bf4a5b88a40968afd217234c00e1fc9a4790dc6105d1ca7979f6eec",
			Ports: []Port{
				{Port: blobPort, Local: blobPort},
				{Port: queuePort, Local: queuePort},
				{Port: tablePort, Local: tablePort},
			},
			command: []string{
				azurite,
				"--blobHost",
				listenHost,
				"--queueHost",
				listenHost,
				"--tableHost",
				listenHost,
				"--disableProductStyleUrl",
				"--disableTelemetry",
			},
			Secret:     AzuriteSecretName,
			SecretKeys: map[string]string{AzureConnectionString: AzureConnectionString},
		},
	}
}
