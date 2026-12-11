package main

// #cgo pkg-config: vips
// #include <vips/vips.h>
import "C"

import (
	"fmt"
	"log"
	"net/http"
)

func main() {
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "libvips %d.%d.%d\n", C.vips_version(0), C.vips_version(1), C.vips_version(2))
	})
	log.Fatal(http.ListenAndServe(":8080", nil))
}
