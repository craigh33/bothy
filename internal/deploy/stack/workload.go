package stack

import (
	"fmt"
	"maps"
	"slices"
	"strconv"

	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/project/config"
)

func (r *renderer) workload(name string, p *config.Project, job, persistent bool) ([]object, error) {
	labels := object{appLabel: name}
	container := object{nameField: name, imageField: name, "imagePullPolicy": "IfNotPresent"}
	maps.Copy(container, p.Container)
	if container[nameField] != name || container[imageField] != name {
		return nil, fmt.Errorf("%s: set image on the project", name)
	}
	if _, ok := p.Pod["containers"]; ok {
		return nil, fmt.Errorf("%s: use container or an overlay to define containers", name)
	}
	pod := object{"containers": []object{container}}
	maps.Copy(pod, p.Pod)
	if len(p.Env) > 0 {
		container["env"] = projectEnvironment(p)
	}
	var ports, service []object
	for i, v := range p.Ports {
		id := "p" + strconv.Itoa(i)
		proto := v.Protocol
		if proto == "" {
			proto = config.TCP
		}
		ports = append(ports, object{nameField: id, "containerPort": v.Port, "protocol": proto})
		service = append(service, object{nameField: id, "port": v.Port, "targetPort": id, "protocol": proto})
	}
	if len(ports) > 0 {
		container["ports"] = ports
	}
	if f := p.Lambda; f != nil {
		labels["bothy-component"] = "lambda"
		if f.Artifact != nil && (p.Build == nil || !*p.Build) {
			lambdaPod(name, f, pod, container)
		}
	}
	template := object{metadataField: object{"labels": labels}, specField: pod}
	meta := object{nameField: name}
	if job {
		pod["restartPolicy"] = "Never"
		return []object{
			{
				apiVersionField: "batch/v1",
				kindField:       "Job",
				metadataField:   meta,
				specField:       object{"template": template, "backoffLimit": 1},
			},
		}, nil
	}
	selector := object{appLabel: name}
	spec := object{"selector": object{"matchLabels": selector}, "template": template}
	docs := []object{
		{
			apiVersionField: "apps/v1",
			kindField:       "Deployment",
			metadataField:   meta,
			specField:       spec,
		},
	}
	if len(service) > 0 {
		docs = append(
			docs,
			object{
				apiVersionField: "v1",
				kindField:       "Service",
				metadataField:   meta,
				specField:       object{"selector": selector, "ports": service},
			},
		)
	}
	if persistent {
		spec["strategy"] = object{"type": "Recreate"}
		// MongoDB creates its claim once and binds its credentials to the claim UID.
		if name == config.MongoDB {
			return docs, nil
		}
		storage := object{
			"accessModes": []string{"ReadWriteOnce"},
			"resources":   object{"requests": object{"storage": "5Gi"}},
		}
		if r.Backend != cluster.Existing {
			storage["storageClassName"] = "standard"
		}
		docs = append(
			docs,
			object{
				apiVersionField: "v1",
				kindField:       "PersistentVolumeClaim",
				metadataField:   object{nameField: name + "-data"},
				specField:       storage,
			},
		)
	}
	return docs, nil
}

func lambdaPod(name string, f *config.Function, pod, container object) {
	container[commandField] = []string{"/usr/local/bin/aws-lambda-rie"}
	container["args"] = []string{"/var/task/bootstrap"}
	mount := object{nameField: "function-code", "mountPath": "/var/task"}
	mounts, _ := container["volumeMounts"].([]any)
	container["volumeMounts"] = append(mounts, mount)
	volumes, _ := pod["volumes"].([]any)
	pod["volumes"] = append(volumes, object{nameField: "function-code", "emptyDir": object{}})
	init, _ := pod["initContainers"].([]any)
	pod["initContainers"] = append(
		init,
		object{
			nameField:    "fetch-function",
			imageField:   "alpine:3.21",
			commandField: []string{"sh", "-ec"},
			"args": []string{
				`wget -qO /tmp/code.zip "$BASE/$VERSION.zip"; unzip -oq /tmp/code.zip -d /var/task; chmod +x /var/task/bootstrap`,
			},
			"env": []object{
				{nameField: "BASE", "value": "http://ministack:4566/" + f.ArtifactBucket() + "/" + name},
				{
					nameField:   "VERSION",
					"valueFrom": object{"configMapKeyRef": object{nameField: name + "-artifact", "key": "version"}},
				},
			},
			"volumeMounts": []object{mount},
		},
	)
}

func projectEnvironment(p *config.Project) []any {
	existing, _ := p.Container["env"].([]any)
	env := slices.Clone(existing)
	for _, key := range slices.Sorted(maps.Keys(p.Env)) {
		env = append(env, object{nameField: key, "value": p.Env[key]})
	}
	return env
}
