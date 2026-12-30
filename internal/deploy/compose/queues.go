package compose

import (
	"cmp"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/craigh33/bothy/internal/cloud/queue"
)

func (p *Plan) addEmulators(declared map[string]Service) error {
	seen := map[string]bool{}
	consumers := map[string]bool{}
	for _, svc := range p.Services {
		if !svc.Enabled || svc.Function == nil || svc.Function.Trigger == nil {
			continue
		}
		trigger := svc.Function.Trigger
		name := trigger.Service()
		if _, exists := declared[name]; exists {
			return fmt.Errorf("service %s is reserved for queue triggers", name)
		}
		key := name + "/" + trigger.Consumer()
		if consumers[key] {
			return fmt.Errorf("choose a distinct queue or pull subscription for %s", svc.Name)
		}
		consumers[key] = true
		if !seen[name] {
			seen[name] = true
			p.Services = append(p.Services, Service{Name: name, Enabled: true, Emulator: trigger.Provider})
		}
	}
	slices.SortFunc(p.Services, func(a, b Service) int { return cmp.Compare(a.Name, b.Name) })
	return nil
}

func (m model) addEmulators(plan Plan, owner string, key []byte) error {
	for _, svc := range plan.Services {
		if svc.Emulator == "" {
			continue
		}
		trigger := queue.Trigger{Provider: svc.Emulator}
		fields := map[string]json.RawMessage{}
		fields["labels"], _ = json.Marshal(map[string]string{ownerLabel: owner})
		fields["ports"], _ = json.Marshal(
			[]map[string]any{{"host_ip": loopback, "target": trigger.Port(), "protocol": "tcp"}},
		)
		switch svc.Emulator {
		case queue.SQS:
			fields["image"], _ = json.Marshal(queue.SQSImage)
			fields["environment"], _ = json.Marshal(
				map[string]string{"MINISTACK_REGION": "eu-west-1", "PERSIST_STATE": "0"},
			)
		case queue.PubSub:
			fields["image"], _ = json.Marshal(queue.PubSubImage)
			fields["command"], _ = json.Marshal(
				[]string{
					"gcloud",
					"beta",
					"emulators",
					"pubsub",
					"start",
					"--quiet",
					"--project=" + queue.Project,
					"--host-port=0.0.0.0:8085",
				},
			)
		case queue.Azurite:
			if len(key) == 0 {
				return errors.New("missing local queue account")
			}
			fields["image"], _ = json.Marshal(queue.AzuriteImage)
			fields["command"], _ = json.Marshal(
				[]string{"azurite-queue", "--queueHost", "0.0.0.0", "--disableProductStyleUrl", "--disableTelemetry"},
			)
			fields["environment"], _ = json.Marshal(
				map[string]string{"AZURITE_ACCOUNTS": "bothylocal:" + base64.StdEncoding.EncodeToString(key)},
			)
		default:
			return errors.New("unknown queue emulator")
		}
		m.Services[svc.Name] = fields
	}
	return nil
}
