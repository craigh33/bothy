// Package postgres runs database maintenance commands against local services.
package postgres

import (
	"errors"
	"io"
	"os"
	"regexp"

	"github.com/craigh33/bothy/internal/deploy/cluster"
	"github.com/craigh33/bothy/internal/host/command"
)

// DatabaseName restricts database names used in commands and snapshot paths.
var DatabaseName = regexp.MustCompile("^[A-Za-z_][A-Za-z0-9_-]*$")

// DefaultDatabase returns the database created by the selected add-on.
func DefaultDatabase(service string) string {
	if service == "postgis" || service == "mysql" {
		return "app"
	}
	return "postgres"
}

// Run executes a local database operation through kubectl.
func Run(s *cluster.Target, service, op, db, input, file string, replace bool) error {
	if !DatabaseName.MatchString(db) {
		return errors.New("expected a local database name")
	}
	if service == "mysql" && op == "connect" {
		cmd := s.Kube(
			"exec",
			"-it",
			"deployment/mysql",
			"--",
			"mysql",
			"--defaults-extra-file=/etc/bothy/client.cnf",
			"--database="+db,
		)
		cmd.Stdin = os.Stdin
		return command.Run(cmd)
	}
	if service != "postgres" && service != "postgis" {
		return errors.New("choose postgres or postgis for this database operation")
	}
	target := "deployment/" + service
	switch op {
	case "restore":
		if input == "" || !replace {
			return errors.New("restore requires --input SNAPSHOT and --replace")
		}
		return restore(s, target, db, input, file)
	case "snapshot":
		return snapshot(s, target, db, file)
	case "connect":
		cmd := s.Kube("exec", "-it", target, "--", "psql", "-U", "postgres", "-d", db)
		cmd.Stdin = os.Stdin
		return command.Run(cmd)
	case "seed", "api-keys":
		if file == "" {
			return errors.New("set SEED_FILE to a local SQL file")
		}
		return seed(s, target, db, file)
	default:
		return errors.New("unknown database operation")
	}
}

func restore(s *cluster.Target, target, db, input, post string) error {
	f, err := os.Open(input)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	var header [5]byte
	if _, err = io.ReadFull(f, header[:]); err != nil || string(header[:]) != "PGDMP" {
		return errors.New("expected a PostgreSQL custom-format snapshot")
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	if s.Owner != "" {
		if err = s.Verify(); err != nil {
			return err
		}
	}
	cmd := s.Kube(
		"exec",
		"-i",
		target,
		"--",
		"pg_restore",
		"-U",
		"postgres",
		"-d",
		db,
		"--clean",
		"--if-exists",
		"--no-owner",
		"--no-privileges",
		"--single-transaction",
	)
	cmd.Stdin = f
	if err = command.Run(cmd); err != nil {
		return err
	}
	if s.Owner == "" && post != "" {
		if err := seed(s, target, db, post); err != nil {
			return err
		}
	}
	if err := command.Run(
		s.Kube("exec", target, "--", "psql", "-U", "postgres", "-d", db, "-c", "ANALYZE"),
	); err != nil {
		return err
	}
	return s.Reclaim()
}

func snapshot(s *cluster.Target, target, db, file string) error {
	if file == "" {
		return errors.New("provide --output for your database snapshot")
	}
	f, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	cmd := s.Kube("exec", target, "--", "pg_dump", "-Fc", "-U", "postgres", "-d", db)
	cmd.Stdout = f
	if err = errors.Join(command.Run(cmd), f.Close()); err != nil {
		err = errors.Join(err, os.Remove(file))
	}
	return err
}

func seed(s *cluster.Target, target, db, file string) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	cmd := s.Kube("exec", "-i", target, "--", "psql", "-U", "postgres", "-d", db, "--set=ON_ERROR_STOP=1", "--file=-")
	cmd.Stdin = f
	return command.Run(cmd)
}
