package cluster

import (
	"fmt"
	"os"
	"regexp"
	"time"
)

// Tunnel opens a loopback forward. Call the returned stop function when finished.
func (s *Target) Tunnel(name, port string) (string, func(), error) {
	cmd := s.Kube("port-forward", "--address=127.0.0.1", "service/"+name, ":"+port)
	f, err := os.CreateTemp("", "bothy-forward-")
	if err != nil {
		return "", nil, err
	}
	defer func() { _ = os.Remove(f.Name()) }()
	cmd.Stdout = f
	cmd.Stderr = f
	err = cmd.Start()
	_ = f.Close()
	if err != nil {
		return "", nil, err
	}
	stop := func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }
	re := regexp.MustCompile(`Forwarding from 127\.0\.0\.1:([0-9]+) -> ` + port)
	for range 300 {
		data, e := os.ReadFile(f.Name())
		if e != nil {
			stop()
			return "", nil, e
		}
		if match := re.FindSubmatch(data); match != nil {
			return "http://127.0.0.1:" + string(match[1]), stop, nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	stop()
	return "", nil, fmt.Errorf("timed out connecting to %s", name)
}
