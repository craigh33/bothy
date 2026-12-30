package app

import (
	"maps"
	"slices"
	"strings"

	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/project/checkout"
	"github.com/craigh33/bothy/internal/project/config"
	"github.com/craigh33/bothy/internal/workspace"
)

const (
	addons         = "addons"
	reset          = "reset"
	OpenProject    = "open"
	Init           = "init"
	Publish        = "publish"
	Listen         = "listen"
	Invoke         = "invoke"
	Proxy          = "proxy"
	Up             = "up"
	Dev            = "dev"
	Source         = "use"
	Restart        = "restart"
	Shell          = "shell"
	Connect        = "connect"
	Follow         = "follow"
	Restore        = "restore"
	SnapshotDB     = "snapshot"
	Seed           = "seed"
	Snapshots      = "snapshots"
	Service        = "service"
	serviceLabel   = "Service"
	Mode           = "mode"
	Local          = "local"
	Published      = "published"
	Default        = "default"
	yes            = "yes"
	no             = "no"
	projectGroup   = "Project"
	launchGroup    = "Launch"
	inspectGroup   = "Inspect"
	dbGroup        = "Database"
	imageField     = "image"
	servicesField  = "services"
	runtimeField   = "runtime"
	profileField   = "profile"
	portField      = "port"
	inputField     = "input"
	nameField      = "name"
	outputField    = "output"
	directoryField = "directory"
	fileField      = "file"
	workspaceGroup = "Workspace"
	repair         = "repair"
	discover       = "discover"
	doctor         = "doctor"
	render         = "render"
	logs           = "logs"
)

// SearchTools matches command names and titles, putting exact commands first.
func SearchTools(catalog []Tool, query string) []Tool {
	q := strings.ToLower(strings.TrimSpace(query))
	switch q {
	case "":
		return catalog
	case "ports --repair":
		q = repair
	case "services --reset":
		q = reset
	}
	var hits []Tool
	for _, t := range catalog {
		command := t.ID
		if t.Group == dbGroup {
			command = "db " + t.ID
		}
		label := strings.ToLower(t.Group + " " + t.Title + " " + command)
		if q == t.ID || q == command {
			hits = slices.Insert(hits, 0, t)
		} else if strings.Contains(label, q) {
			hits = append(hits, t)
		}
	}
	return hits
}

// Tools lists the available commands and fields for a workspace or the picker.
func Tools(w workspace.Workspace, selected string) []Tool {
	file := w.File
	if file == "" {
		file = "."
	}
	tools := projectTools(file, w.State.Environment)
	if w.File == "" {
		return tools
	}
	profile := Field{
		Key: profileField, Label: "Profile", Default: w.Profile(),
		Hint: "Blank for project defaults",
	}
	var names, profiles, previews []string
	if cfg, err := config.Read(w.File, false); err == nil {
		if cfg.Compose != nil {
			return composeTools(tools, w.State, profile)
		}
		if cfg.Infrastructure != nil {
			tools = append(tools, infrastructureTools()...)
		}
		names = slices.Sorted(maps.Keys(cfg.Projects))
		profiles = slices.Sorted(maps.Keys(cfg.Profiles))
		for _, name := range names {
			if cfg.Projects[name].Preview != nil {
				previews = append(previews, name)
			}
		}
	}
	if len(profiles) != 0 {
		profile.Choices = append([]string{""}, profiles...)
	}
	tools = append(launchTools(w.State, profile), tools...)
	tools = append(tools, serviceTools(names, selected, profile)...)
	tools = append(tools, settingsTools(profile)...)
	if len(previews) > 0 {
		choice := previews[0]
		if slices.Contains(previews, selected) {
			choice = selected
		}
		tools = append(
			tools,
			Tool{
				ID:          "preview",
				Group:       inspectGroup,
				Title:       "Show team preview",
				Description: "Read the configured HTTPS link without contacting the preview.",
				Fields: []Field{
					{Key: Service, Label: serviceLabel, Default: choice, Required: true, Choices: previews},
				},
			},
		)
	}
	if w.State.Namespace != "" {
		tools = append(tools, liveTools(selected)...)
		tools = append(tools, databaseTools(selected)...)
	}
	return tools
}

func projectTools(file, environment string) []Tool {
	return []Tool{
		{
			ID:          OpenProject,
			Group:       projectGroup,
			Title:       "Open a project or environment",
			Description: "Select a config path and environment without launching.",
			Fields: []Field{
				{
					Key:      fileField,
					Label:    "Config file",
					Default:  file,
					Required: true,
					Hint:     "Project folder or YAML file",
				},
				{
					Key:     "environment",
					Label:   "Environment",
					Default: environment,
					Hint:    "Clear for the default workspace",
				},
			},
		},
		{
			ID:          Init,
			Group:       projectGroup,
			Title:       "Create bothy.yaml",
			Description: "Detect Dockerfiles, use an image or import Compose.",
			Confirm:     "Write a new .bothy/bothy.yaml in this directory?",
			Fields: []Field{
				{
					Key:      directoryField,
					Label:    "Directory",
					Default:  checkout.Root(file),
					Required: true,
					Hint:     "Existing project directory",
				},
				{Key: imageField, Label: "Image", Hint: "Optional published image"},
				{Key: portField, Label: "Container port", Hint: "Blank to detect the port"},
				{Key: "compose", Label: "Compose file", Hint: "Leave image and port empty to use Compose"},
				{Key: addons, Label: "Add-ons", Hint: "Comma-separated names"},
				{Key: "connect", Label: "Connect", Hint: "Comma-separated dependencies for one service"},
			},
		},
		{
			ID:          "providers",
			Group:       projectGroup,
			Title:       "Compare runtimes",
			Description: "View providers, Kubernetes contexts and build support.",
		},
		{
			ID:          addons,
			Group:       projectGroup,
			Title:       "Browse add-ons",
			Description: "View dependencies, cloud emulators and ports.",
			Fields: []Field{
				{
					Key:     "provider",
					Label:   "Cloud provider",
					Choices: []string{"", "aws", "azure", "gcp"},
					Hint:    "Blank lists all providers",
				},
			},
		},
		{
			ID:          "list",
			Group:       workspaceGroup,
			Title:       "List workspaces",
			Description: "Check IDs, readiness, runtime and config paths.",
		},
		{
			ID:          Proxy,
			Group:       workspaceGroup,
			Title:       "Run HTTP proxy",
			Description: "Serve opted-in projects on *.localhost until closed.",
			Fields: []Field{
				{Key: portField, Label: "Loopback port", Default: "8888", Required: true, Hint: "Local HTTP port"},
			},
		},
		{ID: "version", Group: "Bothy", Title: "Version", Description: "Show the installed Bothy version."},
	}
}

func launchTools(state workspace.State, profile Field) []Tool {
	runtimes := []string{""}
	for _, r := range cluster.Providers() {
		runtimes = append(runtimes, r.Name)
	}
	published := no
	if state.Published {
		published = yes
	}
	settings := []Field{
		profile,
		{Key: Published, Label: "Published only", Choices: []string{no, yes}, Default: published},
		{Key: runtimeField, Label: "Runtime", Choices: runtimes, Hint: "Blank reuses the saved runtime or detects one"},
		{Key: "cluster", Label: "Cluster name", Hint: "Dedicated Kind or Apple cluster suffix"},
		{Key: "context", Label: "Kube context", Hint: "Existing Kubernetes context"},
		{Key: "kubeconfig", Label: "Kubeconfig", Hint: "Path to a trusted kubeconfig"},
		{Key: "registry", Label: "Image registry", Hint: "Opt in to pushing builds for this launch only"},
	}
	dev := []Field{
		{Key: servicesField, Label: "Local projects", Hint: "Comma-separated names or blank for configured builds"},
		{
			Key:     "watch-config",
			Label:   "Watch config",
			Choices: []string{no, yes},
			Hint:    "Reload trusted YAML and service switches",
		},
	}
	return []Tool{
		{
			ID:          doctor,
			Group:       inspectGroup,
			Title:       "Run workspace checks",
			Description: "Check tools, builds, dependencies and available ports.",
			Fields:      settings,
		},
		{
			ID:          render,
			Group:       inspectGroup,
			Title:       "Render manifests",
			Description: "Preview generated Kubernetes resources.",
			Fields:      settings,
			Confirm:     "Rendered manifests may contain secrets. Show them here?",
		},
		{
			ID:          Up,
			Group:       launchGroup,
			Title:       "Start with options",
			Description: "Apply a profile and target runtime using bothy up.",
			Fields:      settings,
			Confirm:     "Apply this configuration? Builds may push to the chosen registry.",
		},
		{
			ID:          Dev,
			Group:       launchGroup,
			Title:       "Develop with options",
			Description: "Run bothy dev with local projects and optional config watching.",
			Fields:      append(dev, settings...),
			Confirm:     "Run trusted builds and jobs? The watch continues after closing the UI.",
		},
	}
}

func serviceTools(names []string, selected string, profile Field) []Tool {
	if !slices.Contains(names, selected) {
		selected = ""
	}
	projects := Field{Key: servicesField, Label: "Projects", Hint: "Comma-separated names or blank for all"}
	source := projects
	source.Required, source.Default, source.Hint = true, selected, strings.Join(names, ", ")
	return []Tool{
		{
			ID:          discover,
			Group:       projectGroup,
			Title:       "Discover checkouts",
			Description: "Check local build directories or clone missing repositories.",
			Fields: []Field{
				projects,
				{
					Key:     "clone",
					Label:   "Clone missing",
					Choices: []string{no, yes},
					Hint:    "Only clone from trusted config",
				},
			},
		},
		{
			ID:          servicesField,
			Group:       workspaceGroup,
			Title:       "Preview services",
			Description: "See enabled projects and image sources for a profile.",
			Fields:      []Field{profile},
		},
		{
			ID:          Source,
			Group:       workspaceGroup,
			Title:       "Change image sources",
			Description: "Choose local, published or default sources for the next launch.",
			Fields:      []Field{source, {Key: Mode, Label: "Source", Choices: []string{Default, Local, Published}}},
			Confirm:     "Save these source preferences?",
		},
		{
			ID:          reset,
			Group:       workspaceGroup,
			Title:       "Reset service switches",
			Description: "Clear selection overrides and keep source preferences.",
			Fields:      []Field{projects},
			Confirm:     "Clear saved switches? An empty list resets all projects.",
		},
	}
}

func liveTools(selected string) []Tool {
	service := Field{
		Key:      Service,
		Label:    serviceLabel,
		Default:  selected,
		Required: true,
		Hint:     "Deployment or project name",
	}
	tail := Field{Key: "tail", Label: "Lines", Default: "100", Hint: "Use -1 for all available lines"}
	return []Tool{
		{ID: "ports", Group: inspectGroup, Title: "Show host ports", Description: "List forwarded service addresses."},
		{
			ID:          repair,
			Group:       workspaceGroup,
			Title:       "Repair port forwards",
			Description: "Reconnect offline ports without redeploying.",
			Confirm:     "Repair this workspace’s port forwards?",
		},
		{
			ID:          "status",
			Group:       inspectGroup,
			Title:       "Show pods",
			Description: "Inspect deployments, pods and forwarded ports.",
		},
		{
			ID:          events,
			Group:       inspectGroup,
			Title:       "Workspace events",
			Description: "Show recent Kubernetes events across the workspace.",
			Fields:      []Field{{Key: "warnings", Label: "Warnings only", Choices: []string{no, yes}}},
		},
		{
			ID:          logs,
			Group:       inspectGroup,
			Title:       "Read logs",
			Description: "Show a log tail or the previous container’s output.",
			Fields:      []Field{service, tail, {Key: "previous", Label: "Previous", Choices: []string{no, yes}}},
		},
		{
			ID:          Follow,
			Group:       inspectGroup,
			Title:       "Follow logs",
			Description: "Stream output until interrupted.",
			Fields:      []Field{service, tail},
			Interactive: true,
		},
		{
			ID:          Shell,
			Group:       workspaceGroup,
			Title:       "Open shell",
			Description: "Open an interactive container shell.",
			Fields:      []Field{service},
			Interactive: true,
		},
		{
			ID:          Restart,
			Group:       workspaceGroup,
			Title:       "Restart service",
			Description: "Restart a single deployment.",
			Fields:      []Field{service},
			Confirm:     "Restart this deployment?",
		},
	}
}

func databaseTools(selected string) []Tool {
	engines := []string{"postgres", "postgis"}
	service := Field{Key: Service, Label: serviceLabel, Choices: engines}
	if slices.Contains(engines, selected) {
		service.Default = selected
	}
	connect := service
	connect.Choices = append(slices.Clone(engines), "mysql")
	if selected == "mysql" {
		connect.Default = selected
	}
	database := Field{Key: "database", Label: "Database", Hint: "Blank uses postgres, or app for PostGIS and MySQL"}
	name := Field{Key: nameField, Label: "Snapshot name", Hint: "Use a name or a file path"}
	return []Tool{
		{
			ID:          Connect,
			Group:       dbGroup,
			Title:       "Connect to database",
			Description: "Open a PostgreSQL, PostGIS or MySQL client.",
			Fields:      []Field{connect, database},
			Interactive: true,
		},
		{
			ID:          Snapshots,
			Group:       dbGroup,
			Title:       "List snapshots",
			Description: "Browse named database snapshots.",
			Fields:      []Field{service, database},
		},
		{
			ID:          SnapshotDB,
			Group:       dbGroup,
			Title:       "Save snapshot",
			Description: "Save a named snapshot or a new archive.",
			Confirm:     "Create a snapshot containing local database data?",
			Fields: []Field{
				service,
				database,
				name,
				{Key: outputField, Label: "Output file", Hint: "Leave both blank for a timestamped name"},
			},
		},
		{
			ID:          Seed,
			Group:       dbGroup,
			Title:       "Seed database",
			Description: "Run a trusted SQL file.",
			Confirm:     "Run this SQL file against the selected database?",
			Fields:      []Field{service, database, {Key: inputField, Label: "SQL file", Required: true}},
		},
		{
			ID:          Restore,
			Group:       dbGroup,
			Title:       "Restore snapshot",
			Description: "Replace database objects from a trusted archive.",
			Confirm:     "Replace archived objects in the destination database? This can delete data.",
			Fields: []Field{
				service,
				database,
				name,
				{Key: "from", Label: "From workspace", Hint: "Source ID or name for a named snapshot"},
				{Key: inputField, Label: "Input archive", Hint: "PostgreSQL archive file"},
			},
		},
	}
}

func composeTools(tools []Tool, state workspace.State, profile Field) []Tool {
	if state.Compose != nil && state.Phase == phaseRunning && !state.CleanupPending &&
		len(state.Compose.Functions) > 0 {
		names := slices.Sorted(maps.Keys(state.Compose.Functions))
		tools = append(tools, functionTools(names, state)...)
	}
	if state.Allows(workspace.Start) {
		tools = append(tools, Tool{
			ID: Up, Group: launchGroup, Title: "Start Compose",
			Description: "Start published images on local Docker.",
			Confirm:     "Start this trusted Compose project?",
			Fields:      []Field{profile},
		})
	}
	return append(
		tools,
		Tool{
			ID:          "plan",
			Group:       projectGroup,
			Title:       "Review Compose",
			Description: "Check services, profiles and shared resources offline.",
			Fields:      []Field{profile},
		},
	)
}

func functionTools(names []string, state workspace.State) []Tool {
	file := Field{Key: inputField, Label: "JSON fixture", Hint: "Path from the project root", Required: true}
	service := Field{Key: Service, Label: "Function", Default: names[0], Choices: names, Required: true}
	tools := []Tool{{
		ID: Invoke, Group: launchGroup, Title: "Invoke function",
		Description: "Replay a JSON fixture against a local container.",
		Confirm:     "Send this fixture to the running function?", Fields: []Field{service, file},
	}}
	var triggered []string
	for _, name := range names {
		if state.Compose.Functions[name].Trigger != nil {
			triggered = append(triggered, name)
		}
	}
	if len(triggered) == 0 {
		return tools
	}
	service.Default, service.Choices = triggered[0], triggered
	return append(tools, Tool{
		ID:          Publish,
		Group:       launchGroup,
		Title:       "Publish message",
		Description: "Queue a JSON fixture locally.",
		Confirm:     "Publish this fixture to the local emulator?",
		Fields:      []Field{service, file},
	},
		Tool{
			ID:          Listen,
			Group:       launchGroup,
			Title:       "Process one message",
			Description: "Poll the function’s queue once.",
			Confirm:     "Deliver one message with up to three attempts?",
			Fields:      []Field{service},
		})
}
