package main

import "testing"

func TestRoutes(t *testing.T) {
	first := state{Name: "shop", Namespace: "bothy-aaaaaaaaaaaa", Phase: "running", HTTP: map[string]int{"api": 8080}}
	second := first
	second.Namespace = "bothy-bbbbbbbbbbbb"
	hosts := routes([]state{first, second})
	if len(hosts) != 2 || hosts["api.shop.aaaaaaaaaaaa.localhost"].stack.Namespace != first.Namespace || hosts["api.shop.bbbbbbbbbbbb.localhost"].stack.Namespace != second.Namespace {
		t.Fatal(hosts)
	}
	second.Environment = "preview"
	hosts = routes([]state{first, second})
	if len(hosts) != 4 || hosts["api.shop.localhost"].stack.Namespace != first.Namespace || hosts["api.shop.preview.localhost"].stack.Namespace != second.Namespace {
		t.Fatal(hosts)
	}
	third := second
	third.Namespace = "bothy-cccccccccccc"
	hosts = routes([]state{first, second, third})
	if _, exists := hosts["api.shop.preview.localhost"]; exists || hosts["api.shop.localhost"].stack.Namespace != first.Namespace {
		t.Fatal(hosts)
	}
	second.Phase = "stopped"
	hosts = routes([]state{first, second})
	if len(hosts) != 2 || hosts["api.shop.localhost"].stack.Namespace != first.Namespace {
		t.Fatal(hosts)
	}
	first.HTTP = nil
	if hosts := routes([]state{first, second}); len(hosts) > 0 {
		t.Fatal(hosts)
	}
}
