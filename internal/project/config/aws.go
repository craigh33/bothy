package config

// AWSConfig declares the resources managed in the local AWS emulator.
type AWSConfig struct {
	Buckets       []string          `json:"Buckets"`
	Topics        []string          `json:"Topics"`
	Queues        []string          `json:"Queues"`
	Subscriptions []SNSSubscription `json:"Subscriptions"`
	Secrets       map[string]string `json:"Secrets"`
}

// SNSSubscription routes a local topic to a local queue in MiniStack.
type SNSSubscription struct {
	Topic  string `json:"Topic"`
	Queue  string `json:"Queue"`
	Filter object `json:"Filter"`
}

// Configured reports whether any emulated resources were requested.
func (c AWSConfig) Configured() bool {
	return len(c.Buckets)+len(c.Topics)+len(c.Queues)+len(c.Subscriptions)+len(c.Secrets) > 0
}

// Trigger configures the bucket or queue that invokes a function.
type Trigger struct {
	Name           string `json:"Name"`
	Prefix         string `json:"Prefix"`
	BatchSize      int    `json:"BatchSize"      yaml:"batchSize"`
	ReportFailures bool   `json:"ReportFailures" yaml:"reportFailures"`
}

// Function describes a Lambda workload and its event sources.
type Function struct {
	Artifact     *Artifact `json:"Artifact"`
	Bucket       string    `json:"Bucket"`
	Architecture string    `json:"Architecture"`
	Timeout      int       `json:"Timeout"`
	Port         int       `json:"Port"`
	Buckets      []Trigger `json:"Buckets"`
	Queues       []Trigger `json:"Queues"`
	Routes       []struct {
		ID     string `json:"ID"`
		Path   string `json:"Path"`
		Method string `json:"Method"`
	} `json:"Routes"`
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
	Path        string `json:"Path"`
	URL         string `json:"URL"`
	GitHub      string `json:"GitHub"`
	GitLab      string `json:"GitLab"`
	Host        string `json:"Host"`
	Tag         string `json:"Tag"`
	Asset       string `json:"Asset"`
	Job         string `json:"Job"`
	Ref         string `json:"Ref"`
	JobArtifact string `json:"JobArtifact" yaml:"jobArtifact"`
}
