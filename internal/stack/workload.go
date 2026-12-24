package stack

import (
	"fmt"
	"maps"
	"slices"
	"strconv"

	"github.com/craigh33/bothy/internal/config"
)

func workload(name string, p *config.Project, job, built bool) ([]object, error) {
	labels := object{"app": name}
	container := object{"name": name, "image": name, "imagePullPolicy": "IfNotPresent"}
	maps.Copy(container, p.Container)
	if container["name"] != name || container["image"] != name {
		return nil, fmt.Errorf("%s: set image on the project", name)
	}
	if _, ok := p.Pod["containers"]; ok {
		return nil, fmt.Errorf("%s: use container or an overlay to define containers", name)
	}
	pod := object{"containers": []object{container}}
	maps.Copy(pod, p.Pod)
	for _, key := range slices.Sorted(maps.Keys(p.Env)) {
		env, _ := container["env"].([]any)
		container["env"] = append(env, object{"name": key, "value": p.Env[key]})
	}
	var ports, service []object
	for i, v := range p.Ports {
		id := "p" + strconv.Itoa(i)
		proto := v.Protocol
		if proto == "" {
			proto = "TCP"
		}
		ports = append(ports, object{"name": id, "containerPort": v.Port, "protocol": proto})
		service = append(service, object{"name": id, "port": v.Port, "targetPort": id, "protocol": proto})
	}
	if len(ports) > 0 {
		container["ports"] = ports
	}
	if f := p.Lambda; f != nil {
		labels["bothy-component"] = "lambda"
		if f.Artifact != nil && !built {
			container["command"] = []string{"/usr/local/bin/aws-lambda-rie"}
			container["args"] = []string{"/var/task/bootstrap"}
			mount := object{"name": "function-code", "mountPath": "/var/task"}
			mounts, _ := container["volumeMounts"].([]any)
			container["volumeMounts"] = append(mounts, mount)
			volumes, _ := pod["volumes"].([]any)
			pod["volumes"] = append(volumes, object{"name": "function-code", "emptyDir": object{}})
			init, _ := pod["initContainers"].([]any)
			pod["initContainers"] = append(
				init,
				object{
					"name":    "fetch-function",
					"image":   "alpine:3.21",
					"command": []string{"sh", "-ec"},
					"args": []string{
						`wget -qO /tmp/code.zip "$BASE/$VERSION.zip"; unzip -oq /tmp/code.zip -d /var/task; chmod +x /var/task/bootstrap`,
					},
					"env": []object{
						{"name": "BASE", "value": "http://ministack:4566/" + f.ArtifactBucket() + "/" + name},
						{
							"name":      "VERSION",
							"valueFrom": object{"configMapKeyRef": object{"name": name + "-artifact", "key": "version"}},
						},
					},
					"volumeMounts": []object{mount},
				},
			)
		}
	}
	template := object{"metadata": object{"labels": labels}, "spec": pod}
	meta := object{"name": name}
	if job {
		pod["restartPolicy"] = "Never"
		return []object{
			{
				"apiVersion": "batch/v1",
				"kind":       "Job",
				"metadata":   meta,
				"spec":       object{"template": template, "backoffLimit": 1},
			},
		}, nil
	}
	selector := object{"app": name}
	docs := []object{
		{
			"apiVersion": "apps/v1",
			"kind":       "Deployment",
			"metadata":   meta,
			"spec":       object{"selector": object{"matchLabels": selector}, "template": template},
		},
	}
	if len(service) > 0 {
		docs = append(
			docs,
			object{
				"apiVersion": "v1",
				"kind":       "Service",
				"metadata":   meta,
				"spec":       object{"selector": selector, "ports": service},
			},
		)
	}
	return docs, nil
}
