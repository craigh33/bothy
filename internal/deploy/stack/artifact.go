package stack

import (
	"cmp"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/craigh33/bothy/internal/project/config"
)

func (r *renderer) artifact(name string, p *config.Project) (object, error) {
	dir := config.ResolvePath(r.Root, p.Context)
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return nil, fmt.Errorf("%s: missing build context %s, set context or check out the project", name, dir)
	}
	rel, err := filepath.Rel(r.Root, dir)
	if err != nil {
		return nil, err
	}
	a := object{imageField: name, "context": rel}
	args := []string{r.Binary, hookCommand, name}
	var deps object
	switch {
	case p.CGOMain != "":
		if info, err := os.Stat(config.ResolvePath(dir, p.CGOMain)); err != nil || !info.IsDir() {
			return nil, fmt.Errorf("%s: missing Go entrypoint", name)
		}
		args = append(args, "cgo", p.CGOMain)
		df, err := filepath.Rel(dir, filepath.Join(r.Root, "deployments/assets/ko-libvips.Dockerfile"))
		if err != nil {
			return nil, err
		}
		deps = object{pathsField: []string{"**/*", df}, "ignore": []string{".git", ".git/**"}}
	case p.Ko != nil:
		a["ko"] = p.Ko
		return a, nil
	case p.Custom != nil:
		a["custom"] = p.Custom
		return a, nil
	default:
		file := cmp.Or(p.Dockerfile, "Dockerfile")
		if info, err := os.Stat(config.ResolvePath(dir, file)); err != nil || info.IsDir() {
			return nil, fmt.Errorf("%s: missing %s in %s", name, file, dir)
		}
		docker := object{"dockerfile": file, "buildArgs": p.BuildArgs}
		args = append(args, "apple", file)
		args, err = appendBuildArgs(args, name, dir, p)
		if err != nil {
			return nil, err
		}
		if len(p.BuildSecrets) > 0 {
			docker["secrets"] = p.BuildSecrets
		}
		if !r.Native {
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

func appendBuildArgs(args []string, name, dir string, p *config.Project) ([]string, error) {
	for _, k := range slices.Sorted(maps.Keys(p.BuildArgs)) {
		args = append(args, "--build-arg", k+"="+p.BuildArgs[k])
	}
	for _, v := range p.BuildSecrets {
		if v["id"] == "" || (v["src"] == "") == (v["env"] == "") {
			return nil, fmt.Errorf("%s: each build secret needs id and either env or src", name)
		}
		from := "env=" + v["env"]
		if v["src"] != "" {
			from = "src=" + config.ResolvePath(dir, v["src"])
		}
		args = append(args, "--secret", "id="+v["id"]+","+from)
	}

	return args, nil
}
