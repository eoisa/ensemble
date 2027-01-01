package staging

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/eoisa/ensemble/internal/config"
)

// Preserve the actual selector, container and binding emitted by stage.
func placedPods(t *testing.T, c *config.Config, p Plan, counts ...int) []byte {
	t.Helper()
	d := p.deployment(worker, c, p.Workers)
	template, err := json.Marshal(d["spec"].(object)["template"])
	if err != nil {
		t.Fatal(err)
	}
	var pods []object
	for node, n := range counts {
		for range n {
			var pod object
			if err = json.Unmarshal(template, &pod); err != nil {
				t.Fatal(err)
			}
			pod["kind"], pod["apiVersion"] = "Pod", "v1"
			m := pod["metadata"].(object)
			m["name"], m["namespace"], m["uid"] = fmt.Sprintf("ensemble-worker-test-%d", len(pods)), p.Namespace, fmt.Sprintf("uid-%d", len(pods))
			m["ownerReferences"] = []object{{"apiVersion": "apps/v1", "kind": "ReplicaSet", "name": "ensemble-worker-test", "controller": true, "uid": "fixture-set"}}
			pod["spec"].(object)["nodeName"] = fmt.Sprintf("restricted-node-%d", node)
			pod["status"] = object{
				"phase": "Running", "conditions": []object{{"type": "Ready", "status": "True"}},
				"containerStatuses": []object{{"name": "worker", "ready": true, "state": object{"running": object{"startedAt": "2026-01-02T00:00:00Z"}}}},
			}
			pods = append(pods, pod)
		}
	}
	out, err := json.Marshal(object{"apiVersion": "v1", "kind": "List", "items": pods})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestWorkerNodes(t *testing.T) {
	c, p, set := lossProfile(t)
	p.WorkerMinDomains = 4
	b := placedPods(t, c, p, 5, 6, 4, 5)
	r, err := CheckWorkerNodes(c, p, set, 10000, 2, bytes.NewReader(b))
	if err != nil || r.Loss != 11 || r.Nodes == nil || r.Nodes.Loss != 2 || r.Nodes.Count != 4 ||
		!slices.Equal(r.Nodes.Replicas, []int{6, 5, 5, 4}) || r.Current.Interrupted != 14300 || r.Current.Remaining != 11700 ||
		r.Nodes.Headroom != 1700 || r.Nodes.RetryHeadroom != -13300 || r.Alternative != nil ||
		!slices.Equal(r.Findings, []string{"retry_allowance", "worker_spread"}) {
		t.Fatal(err, r)
	}
	data, _ := json.Marshal(r)
	for _, private := range []string{"restricted-node", p.Namespace, p.Workers.Login, p.Image, "fixture-set", "uid-", "ensemble-worker-test"} {
		if private != "" && bytes.Contains(data, []byte(private)) {
			t.Fatal("operator details in output")
		}
	}
	p.WorkerMinDomains = 0
	unpinned := placedPods(t, c, p, 2, 8, 10)
	r, err = CheckWorkerNodes(c, p, set, 25000, 2, bytes.NewReader(unpinned))
	if err != nil || r.Loss != 18 || r.Nodes.Headroom != -22400 || !slices.Equal(r.Findings, []string{"worker_loss", "retry_allowance"}) {
		t.Fatal(err, r)
	}
}

func TestWorkerNodesRejectsUnsettledPlacement(t *testing.T) {
	c, p, set := lossProfile(t)
	p.WorkerMinDomains = 4
	b := string(placedPods(t, c, p, 5, 5, 5, 5))
	check := func(body string, lost int) {
		t.Helper()
		if _, err := CheckWorkerNodes(c, p, set, 10000, lost, strings.NewReader(body)); err == nil || strings.Contains(err.Error(), "restricted-node") {
			t.Fatal("invalid observation or sensitive error", err)
		}
	}
	check(b, 0)
	check(b, 5)
	check(b+b, 1)
	check(string(placedPods(t, c, p, 1)), 1)
	for _, change := range [][2]string{
		{`"kind":"List"`, `"kind":"List","metadata":{"continue":"next"}`},
		{`"kind":"List"`, `"kind":"SecretList"`},
		{`"kind":"Pod"`, `"kind":"Pod","Kind":"Pod"`},
		{`"phase":"Running"`, `"phase":"Pending"`},
		{`"status":"True"`, `"status":"False"`},
		{`"ready":true`, `"ready":false`},
		{`"uid":"uid-0"`, `"uid":"uid-1"`},
		{`"uid":"uid-0"`, `"uid":"uid-0","deletionTimestamp":"now"`},
		{`"uid":"fixture-set"`, `"uid":"other-set"`},
		{`"name":"ensemble-worker-test-0"`, `"name":"ensemble-worker-test-1"`},
		{`"nodeName":"restricted-node-0"`, `"nodeName":""`},
		{`"namespace":"` + p.Namespace + `"`, `"namespace":"another-workspace"`},
		{p.Image, "other:tag"},
		{`"maxSkew":1`, `"maxSkew":3`},
		{`"minDomains":4`, `"minDomains":2`},
		{`"app.kubernetes.io/component":"worker"`, `"app.kubernetes.io/component":"api"`},
		{`"name":"ENSEMBLE_STAGE_BINDING"`, `"name":"SOME_OTHER_BINDING"`},
		{`"name":"ENSEMBLE_WORKERS","value":"1300"`, `"name":"ENSEMBLE_WORKERS","value":"1000"`},
	} {
		moved := strings.Replace(b, change[0], change[1], 1)
		if moved == b {
			t.Fatal("control did not match", change[0])
		}
		check(moved, 1)
	}
}

func TestWorkerSpreadRules(t *testing.T) {
	c, p, set := lossProfile(t)
	for _, n := range []int{-1, 1, p.Workers.Replicas + 1} {
		p.WorkerMinDomains = n
		if _, err := CheckCapacity(c, p, set, 25000, 2); err == nil {
			t.Fatal("unsupported spread", n)
		}
	}
	p.WorkerMinDomains = 10
	for _, kind := range []string{api, worker} {
		pool := p.Workers
		if kind == api {
			pool = p.API
		}
		d := p.deployment(kind, c, pool)
		pod := d["spec"].(object)["template"].(object)["spec"].(object)
		if _, ok := pod["topologySpreadConstraints"]; ok != (kind == worker) {
			t.Fatal("spread on wrong role")
		}
	}
}
