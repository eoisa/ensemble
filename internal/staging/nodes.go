package staging

import (
	"encoding/json"
	"errors"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/eoisa/ensemble/internal/config"
	"github.com/eoisa/ensemble/internal/strictjson"
	"github.com/eoisa/ensemble/internal/workset"
)

// WorkerNodes summarizes one operator-supplied snapshot. No pod or node
// names, logins, environment values or object identifiers reach the report.
type WorkerNodes struct {
	Count         int   `json:"observed"`
	Loss          int   `json:"lost"`
	Minimum       int   `json:"minimumDomains,omitempty"`
	Replicas      []int `json:"replicasPerNode"`
	Headroom      int   `json:"slotsAboveTarget"`
	RetryHeadroom int   `json:"retriesAboveLoss"`
}

// Decode the relevant subset of kubectl's JSON output. Unknown fields
// include server defaults, timestamps, admission and runtime details.
type workerList struct {
	APIVersion, Kind string
	Metadata         struct{ Continue string }
	Items            []workerPod
}
type workerPod struct {
	APIVersion, Kind string
	Metadata         struct {
		Name, Namespace, UID string
		Labels               map[string]string
		DeletionTimestamp    *string
		OwnerReferences      []struct {
			APIVersion, Kind, Name, UID string
			Controller                  bool
		}
	}
	Spec struct {
		NodeName, ServiceAccountName string
		NodeSelector                 map[string]string
		Containers                   []struct {
			Name, Image   string
			Command, Args []string
			Env           []struct {
				Name, Value string
				ValueFrom   *json.RawMessage
			}
		}
		TopologySpreadConstraints []struct {
			TopologyKey, WhenUnsatisfiable, NodeAffinityPolicy, NodeTaintsPolicy string
			MaxSkew, MinDomains                                                  int
			MatchLabelKeys                                                       []string
			LabelSelector                                                        struct {
				MatchLabels      map[string]string
				MatchExpressions []json.RawMessage
			}
		}
	}
	Status struct {
		Phase             string
		Conditions        []struct{ Type, Status string }
		ContainerStatuses []struct {
			Name  string
			Ready bool
			State struct{ Running *struct{ StartedAt string } }
		}
	}
}

func (pod workerPod) ready() bool {
	s := pod.Status
	if s.Phase != "Running" || len(s.ContainerStatuses) != 1 {
		return false
	}
	main := s.ContainerStatuses[0]
	if main.Name != worker || !main.Ready || main.State.Running == nil || main.State.Running.StartedAt == "" {
		return false
	}
	seen := false
	for _, cond := range s.Conditions {
		if cond.Type == "Ready" {
			if seen || cond.Status != "True" {
				return false
			}
			seen = true
		}
	}
	return seen
}

func (pod workerPod) matches(p Plan, binding string) bool {
	m, s := pod.Metadata, pod.Spec
	if pod.APIVersion != "v1" || pod.Kind != "Pod" || m.Namespace != p.Namespace ||
		!strings.HasPrefix(m.Name, "ensemble-worker-") || !hostname(m.Name) || m.UID == "" ||
		m.Labels[appKey] != "ensemble" || m.Labels[partKey] != worker ||
		m.DeletionTimestamp != nil || len(m.OwnerReferences) != 1 || !hostname(s.NodeName) ||
		s.ServiceAccountName != "ensemble-worker" || s.NodeSelector["kubernetes.io/os"] != "linux" || len(s.Containers) != 1 {
		return false
	}
	owner := m.OwnerReferences[0]
	if !owner.Controller || owner.APIVersion != "apps/v1" || owner.Kind != "ReplicaSet" || owner.UID == "" ||
		!strings.HasPrefix(owner.Name, "ensemble-worker-") || !strings.HasPrefix(m.Name, owner.Name+"-") {
		return false
	}
	if p.DedicatedNodes && s.NodeSelector[placementKey] != p.nodePool(worker) {
		return false
	}
	if p.WorkerMinDomains > 0 {
		if len(s.TopologySpreadConstraints) != 1 {
			return false
		}
		spread := s.TopologySpreadConstraints[0]
		if spread.TopologyKey != "kubernetes.io/hostname" || spread.MaxSkew != 1 || spread.MinDomains != p.WorkerMinDomains ||
			spread.WhenUnsatisfiable != "DoNotSchedule" || spread.NodeAffinityPolicy != "Honor" || spread.NodeTaintsPolicy != "Honor" ||
			len(spread.MatchLabelKeys) > 0 || len(spread.LabelSelector.MatchExpressions) > 0 ||
			!maps.Equal(spread.LabelSelector.MatchLabels, map[string]string{appKey: "ensemble", partKey: worker}) {
			return false
		}
	}
	proc := s.Containers[0]
	if proc.Name != worker || proc.Image != p.Image || !slices.Equal(proc.Command, []string{"/ensemble"}) || !slices.Equal(proc.Args, []string{worker}) {
		return false
	}
	required := map[string]string{Environment: binding, "ENSEMBLE_POOL_LOGIN": p.Workers.Login, "ENSEMBLE_WORKERS": strconv.Itoa(p.Workers.Slots)}
	if p.Workers.MatrixThreads != 0 {
		required["ENSEMBLE_MATRIX_CHILD_THREADS"] = strconv.Itoa(p.Workers.MatrixThreads)
	}
	seen := map[string]bool{}
	for _, item := range proc.Env {
		if seen[item.Name] {
			return false
		}
		seen[item.Name] = true
		want, ok := required[item.Name]
		if !ok {
			if item.Name == "ENSEMBLE_MATRIX_CHILD_THREADS" {
				return false
			}
			continue
		}
		if item.ValueFrom != nil || item.Value != want {
			return false
		}
		delete(required, item.Name)
	}
	return len(required) == 0
}

// CheckWorkerNodes models simultaneous loss of the N occupied nodes
// holding the most task replicas. It cannot say which slots are busy or
// whether a later reschedule, zone outage or API failure is survivable.
func CheckWorkerNodes(c *config.Config, p Plan, source *workset.Prepared, target, lost int, pods io.Reader) (CapacityCheck, error) {
	var zero CapacityCheck
	if _, err := CheckCapacity(c, p, source, target, 0); err != nil {
		return zero, err
	}
	if lost < 1 || lost > p.Workers.Replicas || pods == nil {
		return zero, errors.New("choose a positive node loss within the observed worker nodes")
	}
	const limit = 64 << 20
	b, err := io.ReadAll(io.LimitReader(pods, limit+1))
	var list workerList
	if err != nil || len(b) > limit || strictjson.Object(b) != nil || json.Unmarshal(b, &list) != nil ||
		list.APIVersion != "v1" || list.Kind != "List" && list.Kind != "PodList" || list.Metadata.Continue != "" {
		return zero, errors.New("expected one complete Kubernetes v1 JSON list of worker pods up to 64 MiB")
	}
	if len(list.Items) != p.Workers.Replicas {
		return zero, errors.New("worker list size differs from the planned replica count")
	}
	binding := p.binding(c.Installation()[0].Digest, worker, p.Workers)
	names, uids, nodes := map[string]bool{}, map[string]bool{}, map[string]int{}
	var ownerID, ownerName string
	for _, pod := range list.Items {
		m := pod.Metadata
		if !pod.matches(p, binding) || !pod.ready() {
			return zero, errors.New("expected ready, nonterminating task workers matching one configured deployment")
		}
		owner := m.OwnerReferences[0]
		if ownerID == "" {
			ownerID, ownerName = owner.UID, owner.Name
		}
		if owner.UID != ownerID || owner.Name != ownerName || names[m.Name] || uids[m.UID] {
			return zero, errors.New("duplicate worker or mixed ReplicaSets")
		}
		names[m.Name], uids[m.UID] = true, true
		nodes[pod.Spec.NodeName]++
	}
	if lost > len(nodes) {
		return zero, errors.New("requested node loss exceeds the occupied worker nodes")
	}
	n := WorkerNodes{Count: len(nodes), Minimum: p.WorkerMinDomains, Loss: lost}
	for _, count := range nodes {
		n.Replicas = append(n.Replicas, count)
	}
	slices.Sort(n.Replicas)
	slices.Reverse(n.Replicas)
	affected := 0
	for _, count := range n.Replicas[:lost] {
		affected += count
	}
	result, err := CheckCapacity(c, p, source, target, affected)
	if err != nil {
		return zero, err
	}
	n.Headroom = result.Current.Remaining - target
	n.RetryHeadroom = result.Retries - result.Current.Interrupted
	result.Nodes = &n
	result.Scenario = "observed_nodes_before_reassignment"
	// A different replica shape would need a new placement observation.
	result.Alternative = nil
	if n.Minimum > 0 && (n.Count < n.Minimum || n.Replicas[0]-n.Replicas[n.Count-1] > 1) {
		result.Findings = append(result.Findings, "worker_spread")
	}
	return result, nil
}
