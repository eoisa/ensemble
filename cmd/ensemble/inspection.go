package main

import (
	"errors"
	"net/url"
	"strconv"
	"strings"

	"github.com/eoisa/ensemble/internal/core"
)

var errInspection = errors.New("use ensemble incidents [--closed] [AFTER], ensemble review-access [AFTER], or ensemble incident ID source|affected|impact|deliveries · see ensemble help")

func revisionPart(s string) bool {
	v, err := strconv.ParseInt(s, 10, 32)
	return err == nil && v > 0 && strconv.FormatInt(v, 10) == s
}

// Ask for exactly one authorized page. Do not fetch a source or walk a
// graph as a side effect of listing cases. Each inspection is audited.
func inspectionPath(args []string) (string, error) {
	if len(args) == 0 {
		return "", errInspection
	}
	cmd, rest := args[0], args[1:]
	path := "/v1/incidents"
	query := url.Values{}
	impact := false
	switch cmd {
	case "incidents":
		if len(rest) > 0 && rest[0] == "--closed" {
			query.Set("state", "closed")
			rest = rest[1:]
		}
	case "review-access":
		path = "/v1/reviews"
	case "incident":
		if len(rest) < 2 || !core.ValidID(rest[0]) {
			return "", errInspection
		}
		path += "/" + rest[0]
		what := rest[1]
		rest = rest[2:]
		switch what {
		case "source":
			if len(rest) != 0 {
				return "", errInspection
			}
			return path + "/source", nil
		case "affected":
			path += "/missions"
		case "impact":
			path += "/impact"
			impact = true
		case "deliveries":
			if len(rest) < 2 || !core.ValidID(rest[0]) || !revisionPart(rest[1]) {
				return "", errInspection
			}
			path += "/impact/" + rest[0] + "/" + rest[1]
			rest = rest[2:]
		default:
			return "", errInspection
		}
	default:
		return "", errInspection
	}
	if len(rest) > 1 {
		return "", errInspection
	}
	if len(rest) == 1 {
		id := rest[0]
		if impact {
			mission, rev, ok := strings.Cut(id, "/")
			if !ok || !revisionPart(rev) {
				return "", errInspection
			}
			id = mission
		}
		if !core.ValidID(id) {
			return "", errInspection
		}
		query.Set("after", rest[0])
	}
	if len(query) > 0 {
		path += "?" + query.Encode()
	}
	return path, nil
}
