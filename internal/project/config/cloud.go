package config

import "github.com/craigh33/bothy/internal/cloud/queue"

const (
	listenHost    = "0.0.0.0"
	GCS           = "gcs"
	PubSub        = "pubsub"
	Azurite       = "azurite"
	ministackPort = queue.SQSPort
	gcsPort       = 4443
	pubsubPort    = queue.PubSubPort
	BlobPort      = 10000
	QueuePort     = queue.AzurePort
	tablePort     = 10002
	CloudProject  = queue.Project
)

// AzuriteSecretName and AzureConnectionString identify the workspace connection string.
const (
	AzuriteSecretName     = "bothy-" + Azurite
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
		GCS: {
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
		PubSub: {
			Provider:    "gcp",
			Description: "Google Cloud Pub/Sub emulator",
			Image:       queue.PubSubImage,
			Ports:       []Port{{Port: pubsubPort, Local: pubsubPort}},
			command: []string{
				"gcloud",
				"beta",
				"emulators",
				PubSub,
				"start",
				"--quiet",
				"--project=" + CloudProject,
				"--host-port=" + listenHost + ":8085",
			},
			Env: map[string]string{"PUBSUB_EMULATOR_HOST": "pubsub:8085", "PUBSUB_PROJECT_ID": CloudProject},
		},
		Azurite: {
			Provider:    "azure",
			Description: "Azure Blob, Queue and Table Storage emulator",
			Image:       queue.AzuriteImage,
			Ports: []Port{
				{Port: BlobPort, Local: BlobPort},
				{Port: QueuePort, Local: QueuePort},
				{Port: tablePort, Local: tablePort},
			},
			command: []string{
				Azurite,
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
