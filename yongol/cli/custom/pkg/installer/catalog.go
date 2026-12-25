package installer

import (
	"encoding/json"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"
)

type release struct {
	Version   string
	Image     string
	Digest    string
	Resources []string
}

var (
	validName   = regexp.MustCompile(`^[a-z][a-z0-9-]{0,48}[a-z0-9]$|^[a-z]$`)
	imageRef    = regexp.MustCompile(`^[a-z0-9]+([.-][a-z0-9]+)*(:[0-9]{1,5})?(/[a-z0-9]+([._-][a-z0-9]+)*)+$`)
	digestRef   = regexp.MustCompile(`^sha256:[a-f0-9]{64}$`)
	cpuValue    = regexp.MustCompile(`^[1-9][0-9]{0,6}m$`)
	memoryValue = regexp.MustCompile(`^[1-9][0-9]{0,6}(Mi|Gi)$`)
)

func allowedName(name string) bool {
	switch name {
	case "trman", "msgman", "tongmun", "default", "postgres", "registry", "cert-manager":
		return false
	}
	return validName.MatchString(name) && !strings.HasPrefix(name, "kube-")
}

func resources(values []string) (map[string]string, error) {
	r := map[string]string{}
	for _, v := range values {
		key, x, ok := strings.Cut(v, "=")
		if !ok || r[key] != "" {
			return nil, errConfig
		}
		switch key {
		case "cpu":
			if !cpuValue.MatchString(x) {
				return nil, errConfig
			}
		case "memory":
			if !memoryValue.MatchString(x) {
				return nil, errConfig
			}
		case "storage":
			if x != "0" && !memoryValue.MatchString(x) {
				return nil, errConfig
			}
		default:
			return nil, errConfig
		}
		r[key] = x
	}
	if r["cpu"] == "" || r["memory"] == "" {
		return nil, errConfig
	}
	return r, nil
}

// 같은 이미지가 여러 버전에 있으면 버전 없이 조회하는 Ready에서 잘못된 판정을 피한다.
func catalog(name, version, image, digest string) (release, error) {
	var zero release
	if version == "" || !allowedName(name) || !imageRef.MatchString(image) || !digestRef.MatchString(digest) {
		return zero, errConfig
	}
	file, err := os.Open(os.Getenv("TRMAN_CATALOG"))
	if err != nil {
		return zero, errConfig
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, 4<<20+1))
	if err != nil || len(raw) > 4<<20 {
		return zero, errConfig
	}
	var contents struct {
		Items []struct {
			Name     string
			Versions []release
		}
	}
	if json.Unmarshal(raw, &contents) != nil {
		return zero, errConfig
	}
	var found []release
	var count int
	for _, item := range contents.Items {
		if item.Name != name {
			continue
		}
		count++
		found = append(found, item.Versions...)
	}
	if count != 1 {
		return zero, errConfig
	}
	matches := slices.DeleteFunc(found, func(v release) bool {
		return v.Image != image || v.Digest != digest || v.Version != version
	})
	if len(matches) != 1 || matches[0].Version == "" {
		return zero, errConfig
	}
	if _, err := resources(matches[0].Resources); err != nil {
		return zero, err
	}
	return matches[0], nil
}
