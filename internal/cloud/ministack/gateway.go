package ministack

import (
	"errors"
	"os"
	"strings"
)

func (api Client) gateway(function, id, path, method string) error {
	if err := api.Call(nil, "apigateway", "get-rest-api", "--rest-api-id", id); errors.Is(err, os.ErrNotExist) {
		if err = api.Call(
			nil,
			"apigateway",
			"create-rest-api",
			"--name",
			id,
			"--tags",
			"ms-custom-id="+id,
			"--binary-media-types",
			"multipart/form-data",
		); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	var result struct{ Items []struct{ Path, ID string } }
	if err := api.Call(&result, "apigateway", "get-resources", "--rest-api-id", id); err != nil {
		return err
	}
	ids := map[string]string{}
	for _, v := range result.Items {
		ids[v.Path] = v.ID
	}
	current, parent := "", ids["/"]
	for part := range strings.SplitSeq(path, "/") {
		if part == "" {
			continue
		}
		current += "/" + part
		if ids[current] == "" {
			var r struct{ ID string }
			if err := api.Call(
				&r,
				"apigateway",
				"create-resource",
				"--rest-api-id",
				id,
				"--parent-id",
				parent,
				"--path-part",
				part,
			); err != nil {
				return err
			}
			ids[current] = r.ID
		}
		parent = ids[current]
	}
	if method == "" {
		method = "POST"
	}
	if err := api.Call(
		nil,
		"apigateway",
		"put-method",
		"--rest-api-id",
		id,
		"--resource-id",
		parent,
		"--http-method",
		method,
		"--authorization-type",
		"NONE",
	); err != nil {
		return err
	}
	uri := "arn:aws:apigateway:" + region + ":lambda:path/2015-03-31/functions/" + arn(
		"lambda",
		"function:"+function,
	) + "/invocations"
	if err := api.Call(
		nil,
		"apigateway",
		"put-integration",
		"--rest-api-id",
		id,
		"--resource-id",
		parent,
		"--http-method",
		method,
		"--type",
		"AWS_PROXY",
		"--integration-http-method",
		"POST",
		"--uri",
		uri,
	); err != nil {
		return err
	}
	return api.Call(nil, "apigateway", "create-deployment", "--rest-api-id", id, "--stage-name", "local")
}
