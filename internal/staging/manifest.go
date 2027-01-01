package staging

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/netip"
	"path"
	"strconv"

	"github.com/eoisa/ensemble/internal/config"
)

type object = map[string]any

const appKey = "app.kubernetes.io/name"
const partKey = "app.kubernetes.io/component"

// Operators own these labels and matching NoSchedule taints. Only a
// trusted provisioning path may label nodes or grant the toleration.
const placementKey = "node-restriction.kubernetes.io/ensemble-pool"

// Keep identity stable across image, secret, price and replica changes.
// A single label on a node can satisfy only one of these selectors.
func (p Plan) nodePool(kind string) string {
	h := sha256.Sum256([]byte("ensemble-pool-v1\x00" + p.Namespace + "\x00" + p.Tenant + "\x00" + p.Space + "\x00" + kind))
	return "ensemble-" + kind + "-" + hex.EncodeToString(h[:20])
}

func labels(kind string) object   { return object{appKey: "ensemble", partKey: kind} }
func selector(kind string) object { return object{"matchLabels": labels(kind)} }
func (p Plan) resource(version, resource, kind string) object {
	return object{"apiVersion": version, "kind": resource, "metadata": object{"name": "ensemble-" + kind, "namespace": p.Namespace, "labels": labels(kind)}}
}

// Render is offline. The output contains references to operator-provisioned
// resources. It contains neither a Secret object nor a migration workload.
func Render(out io.Writer, c *config.Config, p Plan) error {
	if err := p.validate(c); err != nil {
		return err
	}
	var items []object
	kinds := []string{api, worker}
	if p.Publisher != nil {
		kinds = append(kinds, publisher)
	}
	for _, kind := range kinds {
		a := p.resource("v1", "ServiceAccount", kind)
		a["automountServiceAccountToken"] = false
		items = append(items, a, p.network(kind))
	}
	service := p.resource("v1", "Service", api)
	service["spec"] = object{"type": "ClusterIP", "selector": labels(api), "ports": []object{{"name": "http", "port": 7310, "targetPort": "http", "protocol": "TCP"}}}
	items = append(items, service, p.deployment(api, c, p.API), p.deployment(worker, c, p.Workers))
	if p.Publisher != nil {
		items = append(items, p.deployment(publisher, c, *p.Publisher))
	}
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	return enc.Encode(object{"kind": "List", "apiVersion": "v1", "items": items})
}

func (p Plan) deployment(kind string, c *config.Config, pool Pool) object {
	d := p.resource("apps/v1", "Deployment", kind)
	args := []string{"worker"}
	credentialNames := credentialKeys(c.Workspaces[0], kind)
	var env []object
	value := func(name, v string) { env = append(env, object{"name": name, "value": v}) }
	secret := func(name string) {
		env = append(env, object{"name": name, "valueFrom": object{"secretKeyRef": object{"name": pool.Secret, "key": name}}})
	}
	value("ENSEMBLE_CONFIG", "/run/ensemble/config/config.json")
	value("ENSEMBLE_POOL_LOGIN", pool.Login)
	value(Environment, p.binding(c.Installation()[0].Digest, kind, pool))
	secret("ENSEMBLE_DATABASE_URL")
	if kind == api {
		args = []string{"serve"}
		value("ENSEMBLE_API_ONLY", "true")
		value("ENSEMBLE_LISTEN", "0.0.0.0:7310")
		credentialNames = []string{c.OIDC.Secret}
	} else {
		value("ENSEMBLE_WORKERS", strconv.Itoa(pool.Slots))
		if pool.MatrixThreads != 0 {
			value("ENSEMBLE_MATRIX_CHILD_THREADS", strconv.Itoa(pool.MatrixThreads))
		}
	}
	for _, name := range credentialNames {
		secret(name)
	}
	mounts := []object{{"name": "config", "mountPath": "/run/ensemble/config", "readOnly": true}}
	files := []object{{"key": "config.json", "path": "config.json"}}
	if p.Database.CA != "" {
		files = append(files, object{"key": rootFile, "path": rootFile})
	}
	volumes := []object{{"name": "config", "secret": object{"secretName": p.ConfigSecret, "defaultMode": 0440, "items": files}}}
	if p.Publisher != nil && kind != api {
		claim := p.CheckersClaim
		if kind == publisher {
			claim = p.OwnerChecksClaim
		}
		if claim != "" {
			volumes = append(volumes, object{"name": "checks", "persistentVolumeClaim": object{"claimName": claim, "readOnly": true}})
			for _, file := range mountedFiles(c.Workspaces[0], kind) {
				mounts = append(mounts, object{"name": "checks", "mountPath": file, "subPath": path.Base(file), "readOnly": true})
			}
		}
	} else if kind == worker && p.CheckersClaim != "" {
		mounts = append(mounts, object{"name": "checks", "mountPath": checksDir, "readOnly": true})
		volumes = append(volumes, object{"name": "checks", "persistentVolumeClaim": object{"claimName": p.CheckersClaim, "readOnly": true}})
	}
	resources := object{"cpu": strconv.Itoa(pool.CPU) + "m", "memory": strconv.Itoa(pool.Memory) + "Mi"}
	proc := object{
		"name": kind, "image": p.Image, "imagePullPolicy": "IfNotPresent", "command": []string{"/ensemble"}, "args": args,
		"resources": object{"requests": resources, "limits": resources}, "env": env, "volumeMounts": mounts,
		"securityContext": object{"readOnlyRootFilesystem": true, "allowPrivilegeEscalation": false,
			"capabilities": object{"drop": []string{"ALL"}}},
	}
	if kind == api {
		proc["ports"] = []object{{"containerPort": 7310, "name": "http", "protocol": "TCP"}}
		proc["readinessProbe"] = object{"exec": object{"command": []string{"/ensemble", "probe"}}, "timeoutSeconds": 8, "periodSeconds": 10, "failureThreshold": 2}
	}
	pod := object{
		"serviceAccountName": "ensemble-" + kind, "automountServiceAccountToken": false, "enableServiceLinks": false,
		"terminationGracePeriodSeconds": 60, "nodeSelector": object{"kubernetes.io/os": "linux"},
		"securityContext": object{"runAsUser": 65532, "runAsGroup": 65532, "fsGroup": 65532, "runAsNonRoot": true,
			"seccompProfile": object{"type": "RuntimeDefault"}},
		"volumes": volumes, "containers": []object{proc},
	}
	if p.Startup != nil {
		pod["initContainers"] = []object{p.initCheck(kind, proc["resources"].(object))}
	}
	if p.DedicatedNodes {
		value := p.nodePool(kind)
		pod["nodeSelector"].(object)[placementKey] = value
		pod["tolerations"] = []object{{"key": placementKey, "operator": "Equal", "value": value, "effect": "NoSchedule"}}
	}
	if kind == worker && p.WorkerMinDomains > 0 {
		pod["topologySpreadConstraints"] = []object{{
			"maxSkew": 1, "minDomains": p.WorkerMinDomains, "topologyKey": "kubernetes.io/hostname",
			"whenUnsatisfiable": "DoNotSchedule", "labelSelector": selector(worker),
			"nodeAffinityPolicy": "Honor", "nodeTaintsPolicy": "Honor",
		}}
	}
	d["spec"] = object{"replicas": pool.Replicas, "selector": selector(kind),
		"strategy": object{"type": "Recreate"},
		"template": object{"metadata": object{"labels": labels(kind)}, "spec": pod}}
	return d
}

func port(protocol string, number int) object { return object{"protocol": protocol, "port": number} }
func egress(addresses []netip.Prefix, ports ...object) object {
	var peers []object
	for _, address := range addresses {
		peers = append(peers, object{"ipBlock": object{"cidr": address.String()}})
	}
	return object{"to": peers, "ports": ports}
}

func (p Plan) network(kind string) object {
	policy := p.resource("networking.k8s.io/v1", "NetworkPolicy", kind)
	rules := []object{
		egress(p.DNS, port("UDP", 53), port("TCP", 53)),
		egress(p.Database.Addresses, port("TCP", p.Database.Port)),
	}
	spec := object{"podSelector": selector(kind), "policyTypes": []string{"Ingress", "Egress"}}
	if kind == api {
		// Match namespace AND pod in the very same peer.
		gateway := object{
			"namespaceSelector": object{"matchLabels": object{"kubernetes.io/metadata.name": p.Gateway.Namespace}},
			"podSelector":       object{"matchLabels": object{appKey: p.Gateway.Application}},
		}
		spec["ingress"] = []object{{"from": []object{gateway}, "ports": []object{port("TCP", 7310)}}}
		rules = append(rules, egress(p.Identity, port("TCP", 443)))
	} else if kind == publisher {
		rules = append(rules, egress(p.Publication, port("TCP", 443)))
	} else if len(p.Providers) > 0 {
		rules = append(rules, egress(p.Providers, port("TCP", 443)))
	}
	spec["egress"] = rules
	policy["spec"] = spec
	return policy
}
