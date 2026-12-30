package emulator

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/craigh33/bothy/internal/project/config"
)

func accountKey(encoded string) ([]byte, error) {
	data, err := base64.StdEncoding.DecodeString(encoded)
	name, raw, ok := strings.Cut(string(data), ":")
	key, decodeErr := base64.StdEncoding.DecodeString(raw)
	if err != nil || !ok || name != account || decodeErr != nil || len(key) == 0 {
		return nil, errors.New("invalid Azurite workspace account")
	}
	return key, nil
}

func (c client) storage(port int, r config.CloudResources) error {
	names, lookup, create := r.Queues, "?comp=metadata", ""
	if port == config.BlobPort {
		names, lookup, create = r.Containers, "?restype=container", "?restype=container"
	}
	for _, name := range names {
		path := accountPath + name
		if err := c.create(context.Background(), path+lookup, path+create, "", ""); err != nil {
			return fmt.Errorf("storage resource %s: %w", name, err)
		}
	}
	return nil
}

// Azurite uses path-style URLs, so the canonical resource contains the account twice.
func (c client) authorize(req *http.Request) {
	const version = "2021-12-02"
	date := time.Now().UTC().Format(http.TimeFormat)
	req.Header.Set("X-Ms-Date", date)
	req.Header.Set("X-Ms-Version", version)
	resource := []string{"/" + account + req.URL.Path}
	query := req.URL.Query()
	for _, key := range slices.Sorted(maps.Keys(query)) {
		resource = append(resource, strings.ToLower(key)+":"+query.Get(key))
	}
	headers := [12]string{req.Method, 5: req.Header.Get("Content-Type")}
	if req.ContentLength > 0 {
		headers[3] = strconv.FormatInt(req.ContentLength, 10)
	}
	signature := append(headers[:], "x-ms-date:"+date, "x-ms-version:"+version, strings.Join(resource, "\n"))
	mac := hmac.New(sha256.New, c.key)
	mac.Write([]byte(strings.Join(signature, "\n")))
	req.Header.Set("Authorization", "SharedKey "+account+":"+base64.StdEncoding.EncodeToString(mac.Sum(nil)))
}
