package config

// AWSConfig declares the resources managed in the local AWS emulator.
type AWSConfig struct {
	Buckets, Topics, Queues []string
	Subscriptions           []struct {
		Topic, Queue string
		Filter       object
	}
	Secrets map[string]string
}

// Configured reports whether any emulated resources were requested.
func (c AWSConfig) Configured() bool {
	return len(c.Buckets)+len(c.Topics)+len(c.Queues)+len(c.Subscriptions)+len(c.Secrets) > 0
}

// Trigger configures the bucket or queue that invokes a function.
type Trigger struct {
	Name, Prefix   string
	BatchSize      int  `yaml:"batchSize"`
	ReportFailures bool `yaml:"reportFailures"`
}

// Function describes a Lambda workload and its event sources.
type Function struct {
	Artifact             *Artifact
	Bucket, Architecture string
	Timeout, Port        int
	Buckets, Queues      []Trigger
	Routes               []struct{ ID, Path, Method string }
}

// ArtifactBucket returns the staging bucket for the function package.
func (f Function) ArtifactBucket() string {
	if f.Bucket != "" {
		return f.Bucket
	}
	return "bothy-lambda-artifacts"
}

// Artifact identifies a local or published Lambda archive.
type Artifact struct {
	Path, URL, GitHub, GitLab, Host, Tag, Asset, Job, Ref string
	JobArtifact                                           string `yaml:"jobArtifact"`
}
