package k8s

import (
	"slices"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/discovery/cached/memory"
	fakediscovery "k8s.io/client-go/discovery/fake"
	"k8s.io/client-go/restmapper"
)

// The OBJECT cell names the object an event is about, not an Event, so describe
// has to ask for that object. The API server here knows none of them, which
// leaves the events themselves to show.
func TestDescribeEventOpensItsObject(t *testing.T) {
	event := func(ns, name, message string, about corev1.ObjectReference) *corev1.Event {
		return &corev1.Event{
			ObjectMeta:     metav1.ObjectMeta{Name: name, Namespace: ns},
			Message:        message,
			InvolvedObject: about,
		}
	}
	s := newTestStore(t,
		event("shop", "web.1", "Created pod: web-7d9f-x1", corev1.ObjectReference{APIVersion: "apps/v1", Kind: "ReplicaSet", Namespace: "shop", Name: "web-7d9f"}),
		event("other", "web.2", "same name elsewhere", corev1.ObjectReference{APIVersion: "apps/v1", Kind: "ReplicaSet", Namespace: "other", Name: "web-7d9f"}),
		event("shop", "web-pod.1", "Back-off restarting failed container", corev1.ObjectReference{APIVersion: "v1", Kind: "Pod", Namespace: "shop", Name: "web-7d9f-x1"}),
		event("shop", "nightly.1", "Backup started", corev1.ObjectReference{APIVersion: "example.com/v1", Kind: "Backup", Namespace: "shop", Name: "nightly"}),
		event("default", "n1.1", "Node n1 is ready", corev1.ObjectReference{Kind: "Node", Name: "n1"}),
	)
	syncKinds(t, s, kEvents)
	cfg, seen := recordingAPIServer(t)
	s.c.RestConfig = cfg
	disco := s.c.Clientset.Discovery().(*fakediscovery.FakeDiscovery)
	disco.Resources = []*metav1.APIResourceList{
		{GroupVersion: "v1", APIResources: []metav1.APIResource{{Name: "events", Kind: "Event", Namespaced: true}}},
		{GroupVersion: "example.com/v1", APIResources: []metav1.APIResource{{Name: "backups", Kind: "Backup", Namespaced: true}}},
	}
	s.c.Mapper = restmapper.NewDeferredDiscoveryRESTMapper(memory.NewMemCacheClient(disco))

	for _, c := range []struct{ ns, cell, request, message string }{
		{"shop", "replicaset/web-7d9f", "GET /apis/apps/v1/namespaces/shop/replicasets/web-7d9f", "Created pod: web-7d9f-x1"},
		{"shop", "pod/web-7d9f-x1", "GET /api/v1/namespaces/shop/pods/web-7d9f-x1", "Back-off restarting failed container"},
		{"shop", "backup/nightly", "GET /apis/example.com/v1/namespaces/shop/backups/nightly", "Backup started"},
		{"default", "node/n1", "GET /api/v1/nodes/n1", "Node n1 is ready"},
	} {
		_, rows := s.Rows("events", c.ns)
		if !slices.ContainsFunc(rows, func(row []string) bool { return slices.Contains(row, c.cell) }) {
			t.Errorf("no %q cell in the event rows of %s: %v", c.cell, c.ns, rows)
		}
		out, err := s.Describe("events", c.ns, c.cell)
		if err != nil {
			t.Errorf("Describe(%q): %v", c.cell, err)
			continue
		}
		if !slices.Contains(seen(), c.request) {
			t.Errorf("Describe(%q) sent %v, want %s", c.cell, seen(), c.request)
		}
		if !strings.Contains(out, c.message) || strings.Contains(out, "elsewhere") {
			t.Errorf("Describe(%q) does not list just its own events:\n%s", c.cell, out)
		}
	}
}
