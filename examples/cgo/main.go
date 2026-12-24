package main

// #cgo pkg-config: vips
// #include <vips/vips.h>
import "C"

import (
	"fmt"
	"log"
	"net/http"
	"time"
)

func main() {
	http.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, "libvips %d.%d.%d\n", C.vips_version(0), C.vips_version(1), C.vips_version(2))
	})
	server := http.Server{Addr: ":8080", ReadHeaderTimeout: 5 * time.Second}
	log.Fatal(server.ListenAndServe())
}
