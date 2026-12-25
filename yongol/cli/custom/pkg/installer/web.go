package installer

import "context"

// WebReady는 사전에 배치한 같은 이름의 내부 서비스만 읽는다. 임의 URL로 요청을 보내지 않는다.
func WebReady(ctx context.Context, name string, port int) (bool, error) {
	if !allowedName(name) || port < 1 || port > 65535 {
		return false, errConfig
	}
	c, err := localClient()
	if err != nil {
		return false, err
	}
	service, err := c.get(ctx, "services", name)
	if err != nil {
		return false, err
	}
	return serviceMatches(service, name, port), nil
}
func serviceMatches(service object, name string, port int) bool {
	spec := section(service, "spec")
	if !ours(service, name) || text(spec, "type") != "ClusterIP" || text(spec, "clusterIP") == "" || text(spec, "clusterIP") == "None" || len(rows(spec, "externalIPs")) != 0 || spec["publishNotReadyAddresses"] == true {
		return false
	}
	selector := section(spec, "selector")
	if len(selector) != 2 || text(selector, app) != name || text(selector, owner) != "trman" {
		return false
	}
	for _, raw := range rows(spec, "ports") {
		p, _ := raw.(object)
		if text(p, "protocol") == "TCP" && integer(p, "port") == int64(port) && integer(p, "targetPort") == int64(port) {
			return true
		}
	}
	return false
}
