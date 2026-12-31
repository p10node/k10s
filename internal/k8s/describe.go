package k8s

import (
	"bytes"
	"fmt"
	"text/tabwriter"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/kubectl/pkg/describe"
)

// kindToGK maps our builtin kind keys to the GroupKind kubectl's built-in
// describers are registered under.
var kindToGK = map[string]schema.GroupKind{
	"pods":         {Kind: "Pod"},
	"deployments":  {Group: "apps", Kind: "Deployment"},
	"statefulsets": {Group: "apps", Kind: "StatefulSet"},
	"daemonsets":   {Group: "apps", Kind: "DaemonSet"},
	"jobs":         {Group: "batch", Kind: "Job"},
	"cronjobs":     {Group: "batch", Kind: "CronJob"},
	"services":     {Kind: "Service"},
	"ingresses":    {Group: "networking.k8s.io", Kind: "Ingress"},
	"configmaps":   {Kind: "ConfigMap"},
	"secrets":      {Kind: "Secret"},
	"pvcs":         {Kind: "PersistentVolumeClaim"},
	"nodes":        {Kind: "Node"},
	"namespaces":   {Kind: "Namespace"},
	"events":       {Kind: "Event"},

	"replicasets":         {Group: "apps", Kind: "ReplicaSet"},
	"hpas":                {Group: "autoscaling", Kind: "HorizontalPodAutoscaler"},
	"endpoints":           {Kind: "Endpoints"},
	"networkpolicies":     {Group: "networking.k8s.io", Kind: "NetworkPolicy"},
	"resourcequotas":      {Kind: "ResourceQuota"},
	"limitranges":         {Kind: "LimitRange"},
	"pdbs":                {Group: "policy", Kind: "PodDisruptionBudget"},
	"pvs":                 {Kind: "PersistentVolume"},
	"storageclasses":      {Group: "storage.k8s.io", Kind: "StorageClass"},
	"serviceaccounts":     {Kind: "ServiceAccount"},
	"roles":               {Group: "rbac.authorization.k8s.io", Kind: "Role"},
	"rolebindings":        {Group: "rbac.authorization.k8s.io", Kind: "RoleBinding"},
	"clusterroles":        {Group: "rbac.authorization.k8s.io", Kind: "ClusterRole"},
	"clusterrolebindings": {Group: "rbac.authorization.k8s.io", Kind: "ClusterRoleBinding"},
}

func effectiveNS(ns string) string {
	if ns == "" {
		return "default"
	}
	return ns
}

// Describe renders `kubectl describe`-equivalent output: kubectl's built-in
// describers for the kinds it knows, and a generic unstructured describer
// (name/labels/annotations/spec/status/events) for everything else,
// including CRD instances.
func (s *Store) Describe(kind, ns, name string) (string, error) {
	if kind == "customresources" {
		cr, err := s.resolveCR(ns, name)
		if err != nil {
			return "", err
		}
		return s.genericDescribe(cr.gvr, cr.namespaced, cr.ns, name, cr.kind)
	}

	if kind == "events" {
		return s.describeEventObject(ns, name)
	}

	if gk, ok := kindToGK[kind]; ok {
		if d, ok := describe.DescriberFor(gk, s.c.RestConfig); ok {
			ens := ""
			if findKind(kind) != nil && findKind(kind).Namespaced {
				ens = effectiveNS(ns)
			}
			return d.Describe(ens, name, describe.DescriberSettings{ShowEvents: true})
		}
	}

	if kind == "crds" {
		return s.genericDescribe(schema.GroupVersionResource{Group: "apiextensions.k8s.io", Version: "v1", Resource: "customresourcedefinitions"}, false, "", name, "CustomResourceDefinition")
	}

	gvr, namespaced, err := s.gvrFor(kind)
	if err != nil {
		return "", err
	}
	return s.genericDescribe(gvr, namespaced, effectiveNS(ns), name, kind)
}

// describeEventObject describes the object an event is about. The UI names an
// event by its OBJECT cell ("pod/web-1"), which all events of that object
// share, so the cell identifies the object and not one Event.
func (s *Store) describeEventObject(ns, cell string) (string, error) {
	items, err := s.eventLister(ns).Events(effectiveNS(ns)).List(labels.Everything())
	if err != nil {
		return "", err
	}
	var about []corev1.Event
	for _, e := range items {
		if eventObject(e) == cell {
			about = append(about, *e)
		}
	}
	if len(about) == 0 {
		return "", fmt.Errorf("no events about %s in namespace %s", cell, effectiveNS(ns))
	}

	// The object's namespace, not the event's: events about a Node are stored
	// in "default".
	ref := about[0].InvolvedObject
	gk := ref.GroupVersionKind().GroupKind()
	var out string
	if d, ok := describe.DescriberFor(gk, s.c.RestConfig); ok {
		out, err = d.Describe(ref.Namespace, ref.Name, describe.DescriberSettings{ShowEvents: true})
	} else {
		mapping, merr := s.c.Mapper.RESTMapping(gk)
		if merr != nil {
			return "", fmt.Errorf("resolve mapping for %s: %w", cell, merr)
		}
		namespaced := mapping.Scope.Name() == meta.RESTScopeNameNamespace
		out, err = s.genericDescribe(mapping.Resource, namespaced, ref.Namespace, ref.Name, cell)
	}
	if apierrors.IsNotFound(err) {
		return describeGoneObject(cell, about)
	}
	return out, err
}

// describeGoneObject shows what is left of an object that events outlived.
func describeGoneObject(cell string, events []corev1.Event) (string, error) {
	var buf bytes.Buffer
	w := tabwriter.NewWriter(&buf, 0, 8, 2, ' ', 0)
	_, _ = fmt.Fprintf(w, "%s no longer exists, only its events are left.\n\n", cell)
	describe.DescribeEvents(&corev1.EventList{Items: events}, describe.NewPrefixWriter(w))
	if err := w.Flush(); err != nil {
		return "", err
	}
	return buf.String(), nil
}

func (s *Store) genericDescribe(gvr schema.GroupVersionResource, namespaced bool, ns, name, label string) (string, error) {
	gvk, err := s.c.Mapper.KindFor(gvr)
	if err != nil {
		return "", fmt.Errorf("resolve kind for %s: %w", label, err)
	}
	mapping, err := s.c.Mapper.RESTMapping(gvk.GroupKind(), gvk.Version)
	if err != nil {
		return "", fmt.Errorf("resolve mapping for %s: %w", label, err)
	}
	d, ok := describe.GenericDescriberFor(mapping, s.c.RestConfig)
	if !ok {
		return "", fmt.Errorf("no describer available for %s", label)
	}
	nsArg := ""
	if namespaced {
		nsArg = ns
	}
	return d.Describe(nsArg, name, describe.DescriberSettings{ShowEvents: true})
}
