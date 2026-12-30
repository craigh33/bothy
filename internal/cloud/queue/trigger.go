// Package queue describes local queue triggers and their delivery contract.
package queue

import (
	"errors"
	"regexp"
	"strings"
)

const (
	SQS          = "sqs"
	PubSub       = "pubsub"
	Azurite      = "azurite"
	Project      = "bothy-local"
	SQSImage     = "ministackorg/ministack:1.6.6@sha256:5b095350e0766961dfa9b0cafa7c3a620e181602098e37b61f3e053ebc25cb48"
	PubSubImage  = "gcr.io/google.com/cloudsdktool/google-cloud-cli:596.0.2-emulators@sha256:a3c59aaecf004bc3f1d17fa32e2603480b443357886350aed6a7089ee9a6f836"
	AzuriteImage = "mcr.microsoft.com/azure-storage/azurite:3.38.0@sha256:c26024d62bf4a5b88a40968afd217234c00e1fc9a4790dc6105d1ca7979f6eec"
	SQSPort      = 4566
	PubSubPort   = 8085
	AzurePort    = 10001
	poisonSuffix = "-poison"
)

// Trigger identifies one consumer in the current Compose project.
type Trigger struct {
	Provider     string `json:"provider"`
	Queue        string `json:"queue,omitempty"`
	Topic        string `json:"topic,omitempty"`
	Subscription string `json:"subscription,omitempty"`
}

var name = regexp.MustCompile("^[a-z][a-z0-9-]{1,54}[a-z0-9]$")

func (t Trigger) Validate(protocol string) error {
	names := []string{t.Queue}
	switch t.Provider {
	case SQS, Azurite:
		if t.Topic != "" || t.Subscription != "" || t.Provider == SQS && protocol != "lambda" ||
			t.Provider == Azurite && protocol != "http" {
			return errors.New("use queue with a lambda handler for sqs or an http handler for azurite")
		}
	case PubSub:
		if t.Queue != "" || protocol != "cloudevent" {
			return errors.New("use topic and subscription with a cloudevent handler for pubsub")
		}
		names = []string{t.Topic, t.Subscription}
	default:
		return errors.New("choose sqs, pubsub or azurite for trigger.provider")
	}
	for _, n := range names {
		if !name.MatchString(n) || strings.Contains(n, "--") || strings.HasSuffix(n, poisonSuffix) ||
			t.Provider == PubSub && strings.HasPrefix(n, "goog") {
			return errors.New(
				"use local queue, topic and subscription names of 3–56 lowercase letters, digits or single hyphens, reserving -poison for failed deliveries",
			)
		}
	}
	return nil
}

func (t Trigger) Consumer() string {
	if t.Provider == PubSub {
		return t.Subscription
	}
	return t.Queue
}

func (t Trigger) Poison() string { return t.Consumer() + poisonSuffix }

func (t Trigger) Service() string { return "bothy-" + t.Provider }

func (t Trigger) Port() int {
	switch t.Provider {
	case SQS:
		return SQSPort
	case PubSub:
		return PubSubPort
	case Azurite:
		return AzurePort
	default:
		return 0
	}
}
