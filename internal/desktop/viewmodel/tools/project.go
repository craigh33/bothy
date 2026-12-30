package tools

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/craigh33/bothy/internal/app"
	"github.com/craigh33/bothy/internal/desktop/i18n"
	"github.com/craigh33/bothy/internal/project"
	"github.com/craigh33/bothy/internal/project/checkout"
)

// ProjectPreview checks the resolved output and summarises the detected services before init runs.
func ProjectPreview(plan app.Plan) (string, error) {
	dir := plan.Value(directory)
	info, dirErr := os.Stat(dir)
	if dirErr != nil {
		return "", dirErr
	}
	if !info.IsDir() {
		return "", errors.New(i18n.T("Choose an existing directory."))
	}
	existing, err := checkout.InDirectory(dir)
	if err != nil {
		return "", err
	}
	if existing != "" {
		return "", errors.New(i18n.T("File already exists. Open %s instead.", existing))
	}
	destination := filepath.Join(dir, checkout.DefaultFile)
	var port int
	if value := plan.Value("port"); value != "" {
		n, err := strconv.Atoi(value)
		if err != nil || n < 1 || n > 65535 {
			return "", errors.New(i18n.T("Port must be between 1 and 65535."))
		}
		port = n
	}
	services, err := project.Preview(dir, plan.Value("image"), plan.Value(compose), port)
	if err != nil {
		return "", err
	}
	var out strings.Builder
	fmt.Fprintf(
		&out,
		"%s\n%s\n\n%s",
		i18n.T(plan.Confirmation()),
		destination,
		i18n.N("%d service", "%d services", len(services)),
	)
	for _, service := range services {
		out.WriteString("\n" + service.Name)
		if service.Image != "" {
			out.WriteString("   " + service.Image)
		}
		for _, value := range service.Ports {
			fmt.Fprintf(&out, "   :%d", value)
		}
	}
	if plan.Value("image") == "" && plan.Value(compose) == "" && len(services) == 1 && services[0].Image != "" {
		out.WriteString("\n\n" + i18n.T("No Dockerfile found. This creates a sample service."))
	}
	for _, item := range []struct{ key, label string }{
		{compose, "Compose file"},
		{"addons", "Add-ons"},
		{"connect", "Connect"},
	} {
		if value := plan.Value(item.key); value != "" {
			fmt.Fprintf(&out, "\n%s   %s", i18n.T(item.label), value)
		}
	}
	if plan.Value(compose) != "" {
		out.WriteString("\n\n" + i18n.T("Review imported environment values before committing bothy.yaml."))
	}
	return out.String(), nil
}
