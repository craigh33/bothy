package stack

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

func workload(name string, p *Project, job, built bool) ([]object, error) {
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
			pod["initContainers"] = append(init, object{"name": "fetch-function", "image": "alpine:3.21", "command": []string{"sh", "-ec"},
				"args":         []string{`wget -qO /tmp/code.zip "$BASE/$VERSION.zip"; unzip -oq /tmp/code.zip -d /var/task; chmod +x /var/task/bootstrap`},
				"env":          []object{{"name": "BASE", "value": "http://ministack:4566/" + f.bucket() + "/" + name}, {"name": "VERSION", "valueFrom": object{"configMapKeyRef": object{"name": name + "-artifact", "key": "version"}}}},
				"volumeMounts": []object{mount}})
		}
	}
	template := object{"metadata": object{"labels": labels}, "spec": pod}
	meta := object{"name": name}
	if job {
		pod["restartPolicy"] = "Never"
		return []object{{"apiVersion": "batch/v1", "kind": "Job", "metadata": meta, "spec": object{"template": template, "backoffLimit": 1}}}, nil
	}
	selector := object{"app": name}
	docs := []object{{"apiVersion": "apps/v1", "kind": "Deployment", "metadata": meta, "spec": object{"selector": object{"matchLabels": selector}, "template": template}}}
	if len(service) > 0 {
		docs = append(docs, object{"apiVersion": "v1", "kind": "Service", "metadata": meta, "spec": object{"selector": selector, "ports": service}})
	}
	return docs, nil
}

func (s *Stack) artifact(name string, p *Project) (object, error) {
	dir := resolvePath(s.Root, p.Context)
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return nil, fmt.Errorf("%s: missing build context %s, set context or check out the project", name, dir)
	}
	rel, err := filepath.Rel(s.Root, dir)
	if err != nil {
		return nil, err
	}
	a := object{"image": name, "context": rel}
	args := []string{s.Binary, "_hook", name}
	var deps object
	switch {
	case p.CGOMain != "":
		if info, err := os.Stat(resolvePath(dir, p.CGOMain)); err != nil || !info.IsDir() {
			return nil, fmt.Errorf("%s: missing Go entrypoint", name)
		}
		args = append(args, "cgo", p.CGOMain)
		df, err := filepath.Rel(dir, filepath.Join(s.Root, "assets/ko-libvips.Dockerfile"))
		if err != nil {
			return nil, err
		}
		deps = object{"paths": []string{"**/*", df}, "ignore": []string{".git", ".git/**"}}
	case p.Ko != nil:
		a["ko"] = p.Ko
		return a, nil
	case p.Custom != nil:
		a["custom"] = p.Custom
		return a, nil
	default:
		file := p.Dockerfile
		if file == "" {
			file = "Dockerfile"
		}
		if info, err := os.Stat(resolvePath(dir, file)); err != nil || info.IsDir() {
			return nil, fmt.Errorf("%s: missing %s in %s", name, file, dir)
		}
		docker := object{"dockerfile": file, "buildArgs": p.BuildArgs}
		args = append(args, "apple", file)
		for _, k := range slices.Sorted(maps.Keys(p.BuildArgs)) {
			args = append(args, "--build-arg", k+"="+p.BuildArgs[k])
		}
		for _, v := range p.BuildSecrets {
			if v["id"] == "" || (v["src"] == "") == (v["env"] == "") {
				return nil, fmt.Errorf("%s: each build secret needs id and either env or src", name)
			}
			from := "env=" + v["env"]
			if v["src"] != "" {
				from = "src=" + resolvePath(dir, v["src"])
			}
			args = append(args, "--secret", "id="+v["id"]+","+from)
		}
		if !s.Native {
			if len(p.BuildSecrets) > 0 {
				docker["secrets"] = p.BuildSecrets
			}
			a["docker"] = docker
			return a, nil
		}
		deps = object{"dockerfile": object{"path": file, "buildArgs": p.BuildArgs}}
	}
	for i, arg := range args {
		args[i] = "'" + strings.ReplaceAll(arg, "'", "'\"'\"'") + "'"
	}
	a["custom"] = object{"buildCommand": strings.Join(args, " "), "dependencies": deps}
	return a, nil
}

func (s *Stack) Configure(c Config, live bool, allocate func(string, int, int) (int, error)) error {
	plan := Plan{Flags: c.Flags, Secrets: c.Secrets, AWS: c.AWS, Databases: c.Databases, Functions: map[string]Function{}, Stages: []string{}, Build: []string{}, Addons: []string{}, Preload: []Preload{}}
	enabled := map[string]bool{}
	for name := range c.Addons {
		if slices.Contains(builtins, name) {
			enabled[name] = true
		} else {
			plan.Extensions = append(plan.Extensions, name)
		}
	}
	slices.Sort(plan.Extensions)
	if len(c.Flags) > 0 {
		enabled["unleash"] = true
	}
	if len(c.Secrets) > 0 {
		enabled["secrets"] = true
	}
	if enabled["secrets"] {
		enabled["sealed-secrets"] = true
	}
	if len(c.Databases) > 0 {
		enabled["databases"] = true
	}
	if enabled["databases"] || enabled["unleash"] {
		enabled["postgres"] = true
	}
	data, err := os.ReadFile(filepath.Join(s.Root, "skaffold.yaml"))
	if err != nil {
		return err
	}
	var app object
	if err = yaml.Unmarshal(data, &app); err != nil {
		return err
	}
	overlay := func(name string) object {
		k := object{"apiVersion": "kustomize.config.k8s.io/v1beta1", "kind": "Kustomization", "namespace": s.Namespace}
		if s.Owner != "" {
			pairs := object{"bothy.dev/workspace": s.Owner}
			if name != "" {
				pairs["bothy.dev/project"] = name
			}
			k["labels"] = []object{{"pairs": pairs}}
		}
		return k
	}
	used := map[int]bool{}
	forwards := []object{}
	forward := func(name string, p *Port) error {
		if p.Port < 1 || p.Port > 65535 || p.Local < 1 || p.Local > 65535 || p.Protocol != "" && p.Protocol != "TCP" {
			return fmt.Errorf("%s: forwarding requires a valid TCP port and localPort", name)
		}
		if allocate != nil {
			n, err := allocate(name, p.Port, p.Local)
			if err != nil {
				return err
			}
			p.Local = n
		}
		if used[p.Local] {
			return fmt.Errorf("%s: duplicate localPort %d", name, p.Local)
		}
		used[p.Local] = true
		forwards = append(forwards, object{"resourceType": "service", "resourceName": name, "namespace": s.Namespace, "port": p.Port, "localPort": p.Local})
		return nil
	}
	hook := func(args ...string) []object { return []object{{"host": object{"command": args}}} }
	modules := []object{}
	artifacts := []object{}
	var apps []string
	var releases []object
	plan.Releases = map[string]Release{}
	var loadManifests bool
	for _, name := range append(append(slices.Sorted(maps.Keys(c.Projects)), c.JobOrder...), plan.Extensions...) {
		p, job := c.Jobs[name]
		group := "apps"
		if !job {
			p = c.Projects[name]
		} else {
			group = "job-" + name
		}
		extra := p == nil
		if extra {
			a := c.Addons[name]
			group = "addons"
			p = &Project{Image: a.Image, Ports: a.Ports, Container: a.Container, Pod: a.Pod, Env: a.Env}
		} else if !*p.Deploy {
			continue
		}
		built := !extra && *p.Build
		if job && built {
			return fmt.Errorf("%s: jobs require a published image", name)
		}
		if !job && !extra && p.Helm == nil {
			apps = append(apps, "apps/"+name)
		}
		firstForward := len(forwards)
		ports := slices.Clone(p.Ports)
		for i := range ports {
			v := &ports[i]
			if v.Port < 1 || v.Port > 65535 || !slices.Contains([]string{"", "TCP", "SCTP", "UDP"}, v.Protocol) {
				return fmt.Errorf("%s: invalid port or protocol", name)
			}
			if v.Local != 0 {
				if job {
					return fmt.Errorf("%s: cannot forward a job", name)
				}
				if err = forward(name, v); err != nil {
					return err
				}
			}
		}
		if extra && c.Addons[name].preset {
			plan.Presets = append(plan.Presets, name)
			p.Ports = ports
			Services[name].configure(name, p)
		}
		stage := filepath.Join(s.Out, group, name)
		k := overlay(name)
		var image map[string]string
		if built {
			plan.Build = append(plan.Build, name)
			a, err := s.artifact(name, p)
			if err != nil {
				return err
			}
			if p.Helm != nil && live && s.Native {
				a["hooks"] = object{"after": []object{{"command": []string{s.Binary, "_hook", "load-helm", name}}}}
			} else {
				loadManifests = true
			}
			artifacts = append(artifacts, a)
		} else if p.Helm == nil || p.Image != "" {
			if p.Image == "" || strings.ContainsAny(p.Image, " \t\r\n") {
				return fmt.Errorf("%s: specify a published image", name)
			}
			repo, digest, _ := strings.Cut(p.Image, "@")
			tag := p.Tag
			if i := strings.LastIndex(repo, ":"); i > strings.LastIndex(repo, "/") {
				if tag == "" {
					tag = repo[i+1:]
				}
				repo = repo[:i]
			}
			image = map[string]string{"name": name, "newName": repo}
			if digest != "" {
				if p.Tag != "" {
					return fmt.Errorf("%s: choose a tag or digest", name)
				}
				image["digest"] = digest
			} else {
				if tag == "" {
					tag = "latest"
				}
				image["newTag"] = tag
			}
			k["images"] = []map[string]string{image}
			if p.Platform != "" {
				plan.Preload = append(plan.Preload, Preload{p.Platform, stage, image})
			}
		}

		if p.Helm != nil {
			release, target, err := s.chart(name, p, image)
			if err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
			for project, other := range plan.Releases {
				if other.Name == target.Name || other.Deployment == target.Deployment || target.Service != "" && other.Service == target.Service {
					return fmt.Errorf("%s and %s share a Helm release, Deployment or Service", project, name)
				}
			}
			for _, f := range forwards[firstForward:] {
				f["resourceName"] = target.Service
			}
			plan.Releases[name] = target
			releases = append(releases, release)
			continue
		}
		if p.Overlay != "" {
			source := resolvePath(s.Root, p.Overlay)
			if _, err = os.Stat(filepath.Join(source, "kustomization.yaml")); err != nil {
				return err
			}
			path, err := filepath.Rel(stage, source)
			if err != nil {
				return err
			}
			k["resources"] = []string{path}
		} else {
			docs, err := workload(name, p, job, built)
			if err != nil {
				return err
			}
			if extra && c.Addons[name].preset && Services[name].dataDir != "" {
				docs[0]["spec"].(object)["strategy"] = object{"type": "Recreate"}
				docs = append(docs, object{"apiVersion": "v1", "kind": "PersistentVolumeClaim", "metadata": object{"name": name + "-data"},
					"spec": object{"accessModes": []string{"ReadWriteOnce"}, "storageClassName": "standard", "resources": object{"requests": object{"storage": "5Gi"}}}})
			}
			if err = writeYAML(filepath.Join(stage, "workload.yaml"), docs...); err != nil {
				return err
			}
			k["resources"] = []string{"workload.yaml"}
		}
		if p.Lambda != nil {
			enabled["aws-services"] = true
			f := *p.Lambda
			if built {
				f.Artifact = nil
			}
			plan.Functions[name] = f
			if f.Artifact != nil {
				k["configMapGenerator"] = []object{{"name": name + "-artifact", "literals": []string{"version=unresolved"}}}
			}
		}
		if err = writeYAML(filepath.Join(stage, "kustomization.yaml"), k); err != nil {
			return err
		}
		if job {
			path, err := filepath.Rel(s.Root, stage)
			if err != nil {
				return err
			}
			hooks := object{"before": hook(s.Kube("delete", "job", name, "--ignore-not-found").Args...), "after": hook(s.Kube("wait", "--for=condition=complete", "job/"+name, "--timeout=300s").Args...)}
			modules = append(modules, object{"apiVersion": app["apiVersion"], "kind": "Config", "metadata": object{"name": group}, "manifests": object{"kustomize": object{"paths": []string{path}}}, "deploy": object{"kubeContext": s.Context, "kubectl": object{"defaultNamespace": s.Namespace, "hooks": hooks}}})
			plan.Stages = append(plan.Stages, group)
		}
	}
	if len(apps) == 0 && len(releases) == 0 {
		return errors.New("enable at least one project")
	}
	if c.AWS.configured() {
		enabled["aws-services"] = true
	}
	if enabled["aws-services"] {
		enabled["ministack"] = true
	}
	for _, name := range builtins {
		if enabled[name] {
			if _, chart := plan.Releases[name]; chart || slices.Contains(apps, "apps/"+name) {
				return fmt.Errorf("project conflicts with add-on %s", name)
			}
			plan.Addons = append(plan.Addons, name)
		}
	}
	for _, name := range builtins {
		service, ok := Services[name]
		if !ok {
			continue
		}
		a := c.Addons[name]
		source := filepath.Join(s.Root, local, name)
		if a.Overlay != "" {
			source = resolvePath(s.Root, a.Overlay)
		}
		dir := filepath.Join(s.Out, "addons", name)
		path, err := filepath.Rel(dir, source)
		if err != nil {
			return err
		}
		resources := []string{path}
		if name == "lgtm" && enabled["ministack"] {
			vector, err := filepath.Rel(dir, filepath.Join(s.Root, local, "vector"))
			if err != nil {
				return err
			}
			resources = append(resources, vector)
			if s.Owner != "" {
				a.Patches = append(a.Patches, object{"target": object{"kind": "ClusterRoleBinding", "name": "bothy-vector"}, "patch": "- op: replace\n  path: /metadata/name\n  value: bothy-vector-" + s.Owner})
			}
		}
		k := overlay("")
		k["resources"] = resources
		if a.Images != nil {
			k["images"] = a.Images
		}
		if a.Patches != nil {
			k["patches"] = a.Patches
		}
		if err = writeYAML(filepath.Join(dir, "kustomization.yaml"), k); err != nil {
			return err
		}
		if enabled[name] {
			if a.Ports == nil {
				a.Ports = service.Ports
			}
			for _, p := range a.Ports {
				if err = forward(name, &p); err != nil {
					return err
				}
			}
		}
	}
	k := overlay("")
	k["resources"] = apps
	if err = writeYAML(filepath.Join(s.Out, "kustomization.yaml"), k); err != nil {
		return err
	}
	path, err := filepath.Rel(s.Root, s.Out)
	if err != nil {
		return err
	}
	manifests := object{"kustomize": object{"paths": []string{path}}}
	if len(artifacts) > 0 {
		build, ok := app["build"].(object)
		if !ok {
			return errors.New("missing Skaffold build settings")
		}
		build["artifacts"] = artifacts
		if s.Native {
			build["local"] = object{"push": true}
			build["insecureRegistries"] = []string{s.Registry}
		}
		if live && s.Backend == "apple" && loadManifests {
			manifests["hooks"] = object{"after": hook(s.Binary, "_hook", "load")}
		}
	} else {
		delete(app, "build")
	}
	kubectl := object{"defaultNamespace": s.Namespace}
	if _, err = os.Stat(s.functionState()); len(plan.Functions) > 0 || err == nil && enabled["ministack"] {
		kubectl["hooks"] = object{"after": hook(s.Binary, "_hook", "lambdas")}
	}
	deploy := object{"kubeContext": s.Context}
	if len(apps) > 0 {
		deploy["kubectl"] = kubectl
		app["manifests"] = manifests
	} else {
		delete(app, "manifests")
	}
	if len(releases) > 0 {
		flags := []string{"--labels", "bothy.dev/workspace=" + s.Owner, "--hide-notes", "--skip-crds"}
		deploy["helm"] = object{"releases": releases, "flags": object{"install": flags, "upgrade": flags}}
	}
	app["deploy"] = deploy
	app["portForward"] = forwards
	if err = writeYAML(filepath.Join(s.Out, "skaffold.yaml"), append(modules, app)...); err != nil {
		return err
	}
	s.Plan = plan
	return Save(filepath.Join(s.Out, "selection.json"), plan)
}
