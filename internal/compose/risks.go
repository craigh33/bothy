package compose

import (
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

func shared(node yaml.Node) bool {
	var resources map[string]map[string]yaml.Node
	if node.Decode(&resources) != nil {
		return true
	}
	for _, settings := range resources {
		if _, ok := settings["name"]; ok {
			return true
		}
		if _, ok := settings["driver_opts"]; ok {
			return true
		}
		if external, ok := settings["external"]; ok && external.Value != "false" {
			return true
		}
	}
	return false
}

func risks(fields map[string]yaml.Node) []string {
	var flags []string
	for _, key := range []string{"container_name", "extends", "network_mode", "pid", "ipc", "devices", "cap_add", "security_opt", "volumes_from", "use_api_socket", "provider", "post_start", "pre_stop"} {
		if _, ok := fields[key]; ok {
			flags = append(flags, "review "+key)
		}
	}
	if v, ok := fields["privileged"]; ok && v.Value != "false" {
		flags = append(flags, "privileged service")
	}
	if ports, ok := fields["ports"]; ok && unsafeList(ports, unsafePort) {
		flags = append(flags, "fixed host port or non-loopback binding")
	}
	if mounts, ok := fields["volumes"]; ok && unsafeList(mounts, hostMount) {
		flags = append(flags, "host mount or unresolved volume")
	}
	return flags
}

func unsafeList(node yaml.Node, check func(*yaml.Node) bool) bool {
	return node.Kind != yaml.SequenceNode || slices.ContainsFunc(node.Content, check)
}

func unsafePort(node *yaml.Node) bool {
	if node.Kind == yaml.ScalarNode {
		raw := strings.TrimPrefix(node.Value, "127.0.0.1::")
		return raw == node.Value || raw == "" || strings.ContainsAny(raw, "$:")
	}
	var port struct {
		Host      string `yaml:"host_ip"`
		Published string
	}
	return node.Decode(&port) != nil || port.Host != "127.0.0.1" || port.Published != "" && port.Published != "0"
}

func hostMount(node *yaml.Node) bool {
	if node.Kind == yaml.ScalarNode {
		source, _, hasSource := strings.Cut(node.Value, ":")
		if !hasSource {
			return !strings.HasPrefix(source, "/")
		}
		return !label.MatchString(source)
	}
	var mount struct{ Type, Source string }
	return node.Decode(&mount) != nil || mount.Type != "volume" ||
		mount.Source != "" && !label.MatchString(mount.Source)
}
