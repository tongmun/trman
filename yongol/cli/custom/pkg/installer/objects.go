package installer

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	app        = "app.kubernetes.io/name"
	owner      = "app.kubernetes.io/managed-by"
	versionKey = "tongmun.com/version"
)

func meta(name string) object {
	return object{"name": name, "namespace": name, "labels": object{app: name, owner: "trman"}}
}
func ours(obj object, name string) bool {
	m := section(obj, "metadata")
	labels := section(m, "labels")
	return text(m, "name") == name && text(m, "namespace") == name && text(m, "resourceVersion") != "" && m["deletionTimestamp"] == nil && len(rows(m, "ownerReferences")) == 0 && text(labels, app) == name && text(labels, owner) == "trman"
}

func serviceAccount(name string) object {
	return object{"apiVersion": "v1", "kind": "ServiceAccount", "metadata": meta(name), "automountServiceAccountToken": false}
}
func certificate(name string) object {
	return object{"apiVersion": "cert-manager.io/v1", "kind": "Certificate", "metadata": meta(name), "spec": object{
		"secretName": name + "-client-tls",
		"issuerRef":  object{"name": name, "kind": "Issuer", "group": "cert-manager.io"},
		"isCA":       false, "usages": []any{"client auth"},
		"uris":       []any{"spiffe://tongmun.com/ns/" + name + "/sa/" + name},
		"privateKey": object{"rotationPolicy": "Always"},
	}}
}

func validCertificate(cert object, name string) bool {
	spec := section(cert, "spec")
	for _, k := range []string{"dnsNames", "ipAddresses", "emailAddresses", "otherNames", "commonName", "subject", "literalSubject", "nameConstraints", "secretTemplate", "keystores", "additionalOutputFormats"} {
		if spec[k] != nil {
			return false
		}
	}
	return includes(spec, section(certificate(name), "spec"))
}

func certReady(cert object) bool {
	status := section(cert, "status")
	start, err := time.Parse(time.RFC3339, text(status, "notBefore"))
	if err != nil || start.After(time.Now()) {
		return false
	}
	expires, e := time.Parse(time.RFC3339, text(status, "notAfter"))
	gen := integer(section(cert, "metadata"), "generation")
	if e != nil || !expires.After(time.Now()) || gen < 1 {
		return false
	}
	for _, v := range rows(status, "conditions") {
		cond, _ := v.(object)
		if text(cond, "type") == "Ready" {
			return text(cond, "status") == "True" && integer(cond, "observedGeneration") == gen
		}
	}
	return false
}

func storageSize(v string) int {
	if len(v) < 3 {
		return 0
	}
	x, _ := strconv.Atoi(v[:len(v)-2])
	if strings.HasSuffix(v, "Gi") {
		x *= 1024
	}
	return x
}

func deployment(name string, r release) object {
	values, _ := resources(r.Resources)
	limits := object{"cpu": values["cpu"], "memory": values["memory"]}
	vols := []any{
		object{"name": "client", "secret": object{"secretName": name + "-client-tls", "defaultMode": 0440}},
		object{"name": "trust", "configMap": object{"name": name + "-msgman-ca"}},
		object{"name": "cache", "emptyDir": object{}},
	}
	mounts := []any{
		object{"name": "client", "mountPath": "/run/client", "readOnly": true},
		object{"name": "trust", "mountPath": "/run/trust", "readOnly": true},
		object{"name": "cache", "mountPath": "/tmp"},
	}
	if storageSize(values["storage"]) > 0 {
		vols = append(vols, object{"name": "data", "persistentVolumeClaim": object{"claimName": name}})
		mounts = append(mounts, object{"name": "data", "mountPath": "/data"})
	}
	container := object{
		"name": name, "image": r.Image + "@" + r.Digest, "imagePullPolicy": "IfNotPresent",
		"env": []any{
			object{"name": "TONGMUN_CLIENT_URL", "value": "wss://msgman.msgman.svc:8443/ws"},
			object{"name": "TONGMUN_CLIENT_INSTANCE", "value": name},
			object{"name": "TONGMUN_CLIENT_CA_FILE", "value": "/run/trust/ca.crt"},
			object{"name": "TONGMUN_CLIENT_CERT_FILE", "value": "/run/client/tls.crt"},
			object{"name": "TONGMUN_CLIENT_KEY_FILE", "value": "/run/client/tls.key"},
			object{"name": "XDG_CACHE_HOME", "value": "/tmp"},
		},
		"volumeMounts":    mounts,
		"resources":       object{"requests": limits, "limits": limits},
		"securityContext": object{"allowPrivilegeEscalation": false, "readOnlyRootFilesystem": true, "capabilities": object{"drop": []any{"ALL"}}},
	}
	pod := object{
		"serviceAccountName": name, "automountServiceAccountToken": false, "enableServiceLinks": false,
		"containers": []any{container}, "volumes": vols,
		"securityContext": object{"runAsNonRoot": true, "runAsUser": 65532, "runAsGroup": 65532, "fsGroup": 65532, "seccompProfile": object{"type": "RuntimeDefault"}},
	}
	labels := section(meta(name), "labels")
	template := object{"metadata": object{"labels": labels, "annotations": object{versionKey: r.Version}}, "spec": pod}
	return object{"apiVersion": "apps/v1", "kind": "Deployment", "metadata": meta(name),
		"spec": object{"replicas": 1, "selector": object{"matchLabels": labels}, "strategy": object{"type": "Recreate"}, "template": template}}
}

// API 서버의 기본 필드는 허용하되 목록은 원소와 순서까지 대조한다.
func includes(got, want any) bool {
	switch w := want.(type) {
	case object:
		g, ok := got.(object)
		if !ok {
			return false
		}
		for k, v := range w {
			if k == "memory" || k == "cpu" {
				if sameQuantity(text(g, k), text(w, k)) {
					continue
				}
			}
			if !includes(g[k], v) {
				return false
			}
		}
		return true
	case []any:
		g, ok := got.([]any)
		return ok && slices.EqualFunc(g, w, includes)
	case int:
		n, ok := got.(json.Number)
		return ok && string(n) == strconv.Itoa(w)
	}
	return got == want
}

func sameQuantity(s, w string) bool {
	if memoryValue.MatchString(w) && memoryValue.MatchString(s) {
		return storageSize(s) == storageSize(w)
	}
	return cpuValue.MatchString(w) && s+"000m" == w
}

func matches(d, want object) bool {
	spec := section(d, "spec")
	pod := section(spec, "template", "spec")
	if len(rows(pod, "containers")) != 1 || len(rows(pod, "initContainers")) != 0 || pod["hostNetwork"] == true || pod["hostPID"] == true || pod["hostIPC"] == true {
		return false
	}
	container, _ := rows(pod, "containers")[0].(object)
	if section(container, "securityContext")["privileged"] == true {
		return false
	}
	for _, k := range []string{"command", "args", "envFrom", "lifecycle", "volumeDevices"} {
		if container[k] != nil {
			return false
		}
	}
	for _, k := range []string{"selector", "strategy", "template"} {
		if !includes(spec[k], section(want, "spec")[k]) {
			return false
		}
	}
	return true
}
