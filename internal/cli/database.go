package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/craigh33/bothy/internal/addons/postgres"
	"github.com/craigh33/bothy/internal/project/config"
	"github.com/craigh33/bothy/internal/workspace"
)

type databaseCommand struct {
	service                   string
	name, from, input, output string
	replace, asJSON           bool
}

func (c databaseCommand) run(w *workspace.Workspace, args []string) error {
	op := args[0]
	if c.service == "" {
		c.service = postgresService
	}
	if op != dbSnapshots {
		if err := w.RequireManaged(c.service); err != nil {
			return err
		}
	}
	db, err := c.database(args)
	if err != nil {
		return err
	}
	if err = c.validateFlags(op); err != nil {
		return err
	}
	dir, err := c.snapshotDir(w, op, db)
	if err != nil {
		return err
	}
	switch op {
	case dbSnapshots:
		return c.listSnapshots(dir, db)
	case dbSnapshot:
		return c.saveSnapshot(w, dir, db)
	case dbRestore:
		if c.name != "" {
			c.input = filepath.Join(dir, c.name+".pgc")
		}
		if !c.replace || c.input == "" {
			return errors.New("restore requires --replace and either --name or --input")
		}
		return postgres.Run(&w.Target, c.service, op, db, c.input, "", true)
	case dbSeed:
		if c.input == "" {
			return errors.New("seed requires --input FILE.sql")
		}
		if err := w.Verify(); err != nil {
			return err
		}
		return postgres.Run(&w.Target, c.service, op, db, "", c.input, false)
	default:
		if err := w.Verify(); err != nil {
			return err
		}
		return postgres.Run(&w.Target, c.service, op, db, "", "", false)
	}
}

func (c databaseCommand) database(args []string) (string, error) {
	op, db := args[0], postgres.DefaultDatabase(c.service)
	switch c.service {
	case postgresService, "postgis":
	case "mysql":
		if op != "connect" {
			return "", errors.New("mysql supports db connect only")
		}
	default:
		return "", errors.New("choose postgres, postgis or mysql")
	}
	if len(args) == 2 {
		db = args[1]
	}
	if !postgres.DatabaseName.MatchString(db) {
		return "", errors.New("expected a local database name")
	}
	return db, nil
}

func (c databaseCommand) validateFlags(op string) error {
	if c.name != "" && !config.Slug.MatchString(c.name) {
		return errors.New("choose a lowercase snapshot name up to 40 characters using letters, digits and hyphens")
	}
	if c.name != "" && (op != dbSnapshot && op != dbRestore || c.input != "" || c.output != "") {
		return errors.New("use --name instead of a file path for snapshot or restore")
	}
	if (c.input != "" && op != dbSeed && op != dbRestore) ||
		(c.output != "" && op != dbSnapshot) || (c.replace && op != dbRestore) ||
		(c.asJSON && op != dbSnapshots) {
		return fmt.Errorf("unexpected flags for db %s", op)
	}
	return nil
}

func (c databaseCommand) snapshotDir(w *workspace.Workspace, op, db string) (string, error) {
	root := w.DataDir
	if c.from != "" {
		if op != dbRestore || c.name == "" {
			return "", errors.New("--from requires restore with --name")
		}
		list, err := workspace.List(w.Home)
		if err != nil {
			return "", err
		}
		source, err := list.Select(c.from)
		if err != nil {
			return "", err
		}
		if !regexp.MustCompile("^bothy-[a-f0-9]{12}$").MatchString(source.Namespace) {
			return "", errors.New("invalid source namespace")
		}
		root = filepath.Join(w.Home, "stacks", strings.TrimPrefix(source.Namespace, "bothy-"))
	}
	dir := filepath.Join(root, "snapshots", db)
	if c.service == "postgis" {
		dir = filepath.Join(root, "postgis-snapshots", db)
	}
	return dir, nil
}

func (c databaseCommand) listSnapshots(dir, db string) error {
	entries, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	type snapshot struct {
		Name     string    `json:"name"`
		Size     int64     `json:"bytes"`
		Modified time.Time `json:"modified"`
	}
	rows := []snapshot{}
	for _, file := range entries {
		name, ok := strings.CutSuffix(file.Name(), ".pgc")
		if !ok || !config.Slug.MatchString(name) || !file.Type().IsRegular() {
			continue
		}
		info, err := file.Info()
		if err != nil {
			return err
		}
		rows = append(rows, snapshot{name, info.Size(), info.ModTime().UTC()})
	}
	if c.asJSON {
		return json.NewEncoder(os.Stdout).Encode(rows)
	}
	if len(rows) == 0 {
		fmt.Fprintln(os.Stdout, "No snapshots saved for", db)
	}
	for _, row := range rows {
		fmt.Fprintf(os.Stdout, "%-40s %9d bytes  %s\n", row.Name, row.Size, row.Modified.Format(time.RFC3339))
	}
	return nil
}

func (c databaseCommand) saveSnapshot(w *workspace.Workspace, dir, db string) error {
	if c.output != "" {
		return postgres.Run(&w.Target, c.service, dbSnapshot, db, "", c.output, false)
	}
	if c.name == "" {
		c.name = time.Now().UTC().Format("snapshot-20060102-150405")
	}
	target := filepath.Join(dir, c.name+".pgc")
	if _, err := os.Lstat(target); err == nil {
		return fmt.Errorf("snapshot %s already exists", c.name)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(dir, ".pending-")
	if err != nil {
		return err
	}
	defer func() {
		if err := os.RemoveAll(tmp); err != nil {
			fmt.Fprintln(os.Stderr, "bothy cleanup:", err)
		}
	}()
	file := filepath.Join(tmp, "dump")
	if err = postgres.Run(&w.Target, c.service, dbSnapshot, db, "", file, false); err != nil {
		return err
	}
	// Publish complete dumps without replacing a concurrent snapshot.
	if err = os.Link(file, target); err != nil {
		return err
	}
	fmt.Fprintln(os.Stdout, "Saved snapshot", c.name)
	return nil
}
