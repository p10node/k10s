// Package mock is the offline demo backend: it implements domain.Source with
// static, in-memory fake cluster data, no network calls. It backs the
// headless dev renderer (cmd/shot) and is the fallback when k10s can't reach
// a real cluster.
package mock

import (
	"github.com/p10node/k10s/internal/domain"
)

// node is one row of the fake cluster's node list.
type node struct {
	Name   string
	Status string
	Role   string
	Ver    string
	CPU    int // percent
	Mem    int // percent
	Age    string
}

// nsRow is a table row that only exists in a namespace other than "default"
// — rows in a resourceDef's base Rows field are implicitly namespace
// "default".
type nsRow struct {
	NS  string
	Row []string
}

// resourceDef is one entry of the left panel plus its table payload.
type resourceDef struct {
	domain.Kind
	Rows  [][]string
	Extra []nsRow // rows living in a non-default namespace
}

var podActions = []string{domain.ADescribe, domain.AYAML, domain.ALogs, domain.AShell, domain.AShellOut, domain.APortFwd, domain.ATop, domain.AEdit, domain.ADelete}
var wlActions = []string{domain.ADescribe, domain.AYAML, domain.ALogs, domain.ARestart, domain.AScale, domain.AEdit, domain.ADelete}
var basicActions = []string{domain.ADescribe, domain.AYAML, domain.AEdit, domain.ADelete}
var nodeActions = []string{domain.ADescribe, domain.AYAML, domain.ATop, domain.ACordon, domain.ADrain, domain.AEdit}
var rsActions = []string{domain.ADescribe, domain.AYAML, domain.ALogs, domain.AScale, domain.AEdit, domain.ADelete}
var daemonSetActions = []string{domain.ADescribe, domain.AYAML, domain.ALogs, domain.ARestart, domain.AEdit, domain.ADelete}

// clusterNodes are the fake cluster's nodes (header gauges + "nodes" kind).
var clusterNodes = []node{
	{"ip-10-0-1-14.ap-southeast-1", "Ready", "control-plane", "v1.31.4", 34, 61, "128d"},
	{"ip-10-0-2-88.ap-southeast-1", "Ready", "worker", "v1.31.4", 72, 55, "128d"},
	{"ip-10-0-3-51.ap-southeast-1", "NotReady", "worker", "v1.31.4", 9, 12, "17d"},
}

const clusterVersion = "v1.31.4"

// contexts available for :ctx switching.
// Every demo context is named for what it is. They used to read
// "prod-eu-west-1" / "gke-prod-asia", which look exactly like somebody's
// real clusters — in a screenshot, in a bug report, or in the header of a
// k10s that quietly fell back to the demo. domain.IsDemoContext keys off
// this prefix, so a name outside it would also stop routing here.
var contexts = []string{
	domain.DemoContext,
	domain.DemoContext + "-staging",
	domain.DemoContext + "-prod",
}

var resourceFixtures = []resourceDef{
	{
		Kind: domain.Kind{Key: "pods", Name: "Pods", Short: "po", Group: "Workloads", Namespaced: true,
			Cols: []string{"NAME", "READY", "STATUS", "RESTARTS", "CPU", "MEM", "NODE", "AGE"}, Allowed: podActions},
		Rows: [][]string{
			{"api-gateway-7d9f4c8b6d-2xk4p", "1/1", "Running", "0", "142m", "310Mi", "ip-10-0-2-88", "6d"},
			{"api-gateway-7d9f4c8b6d-hv8qz", "1/1", "Running", "0", "128m", "298Mi", "ip-10-0-1-14", "6d"},
			{"auth-service-5c7b9d4f8-lm2rt", "1/1", "Running", "2", "64m", "188Mi", "ip-10-0-2-88", "14d"},
			{"billing-worker-6f8d9c5b7-qq91x", "0/1", "CrashLoopBackOff", "17", "0m", "24Mi", "ip-10-0-2-88", "3h"},
			{"cache-redis-0", "1/1", "Running", "0", "22m", "512Mi", "ip-10-0-1-14", "62d"},
			{"cache-redis-1", "1/1", "Running", "0", "19m", "498Mi", "ip-10-0-2-88", "62d"},
			{"migrate-db-29341-8kdlp", "0/1", "Completed", "0", "0m", "0Mi", "ip-10-0-1-14", "51m"},
			{"notify-consumer-84fbb9c7c-5wnjd", "1/1", "Running", "1", "88m", "241Mi", "ip-10-0-3-51", "9d"},
			{"payment-api-9d7c8f6b5-t4z8v", "2/2", "Running", "0", "204m", "722Mi", "ip-10-0-2-88", "2d"},
			{"payment-api-9d7c8f6b5-wr3nc", "1/2", "Pending", "0", "-", "-", "<none>", "4m"},
			{"search-indexer-7c9b4d8f6-jx0pm", "1/1", "Running", "0", "310m", "1.2Gi", "ip-10-0-2-88", "21d"},
			{"web-frontend-6b8c7d9f5-c8trq", "1/1", "Running", "0", "76m", "180Mi", "ip-10-0-1-14", "1d"},
			{"web-frontend-6b8c7d9f5-nb4kd", "1/1", "Running", "0", "71m", "176Mi", "ip-10-0-3-51", "1d"},
			{"web-frontend-6b8c7d9f5-zp7gx", "1/1", "Terminating", "0", "18m", "92Mi", "ip-10-0-2-88", "1d"},
		},
		Extra: []nsRow{
			{"kube-system", []string{"coredns-6d4b75cb6d-4x9kp", "1/1", "Running", "0", "3m", "18Mi", "ip-10-0-1-14", "128d"}},
			{"kube-system", []string{"coredns-6d4b75cb6d-9zt2q", "1/1", "Running", "0", "3m", "17Mi", "ip-10-0-2-88", "128d"}},
			{"kube-system", []string{"kube-proxy-vwj4r", "1/1", "Running", "0", "2m", "24Mi", "ip-10-0-2-88", "128d"}},
			{"monitoring", []string{"prometheus-server-0", "2/2", "Running", "0", "180m", "890Mi", "ip-10-0-1-14", "62d"}},
			{"monitoring", []string{"grafana-7f9c8d6b5-k2m1p", "1/1", "Running", "0", "12m", "156Mi", "ip-10-0-2-88", "62d"}},
			{"staging", []string{"checkout-api-8f7d6c5b4-x1y2z", "1/1", "Running", "0", "45m", "210Mi", "ip-10-0-2-88", "5d"}},
			{"staging", []string{"checkout-api-8f7d6c5b4-a3b4c", "0/1", "CrashLoopBackOff", "9", "0m", "31Mi", "ip-10-0-2-88", "5d"}},
		},
	},
	{
		Kind: domain.Kind{Key: "deployments", Name: "Deployments", Short: "deploy", Group: "Workloads", Namespaced: true,
			Cols: []string{"NAME", "READY", "UP-TO-DATE", "AVAILABLE", "IMAGE", "AGE"}, Allowed: wlActions},
		Rows: [][]string{
			{"api-gateway", "2/2", "2", "2", "ghcr.io/p10/api-gateway:1.24.0", "48d"},
			{"auth-service", "1/1", "1", "1", "ghcr.io/p10/auth:3.8.1", "121d"},
			{"billing-worker", "0/1", "1", "0", "ghcr.io/p10/billing:0.9.4", "12d"},
			{"notify-consumer", "1/1", "1", "1", "ghcr.io/p10/notify:2.2.0", "34d"},
			{"payment-api", "1/2", "2", "1", "ghcr.io/p10/payment:5.1.7", "77d"},
			{"search-indexer", "1/1", "1", "1", "ghcr.io/p10/indexer:1.0.9", "21d"},
			{"web-frontend", "3/3", "3", "3", "ghcr.io/p10/web:2026.8.3", "9d"},
		},
		Extra: []nsRow{
			{"kube-system", []string{"coredns", "2/2", "2", "2", "registry.k8s.io/coredns/coredns:v1.11.3", "128d"}},
			{"monitoring", []string{"grafana", "1/1", "1", "1", "grafana/grafana:11.2.0", "62d"}},
			{"staging", []string{"checkout-api", "1/2", "2", "1", "ghcr.io/p10/checkout-api:2.3.0", "5d"}},
		},
	},
	{
		Kind: domain.Kind{Key: "replicasets", Name: "ReplicaSets", Short: "rs", Group: "Workloads", Namespaced: true,
			Cols: []string{"NAME", "DESIRED", "CURRENT", "READY", "AGE"}, Allowed: rsActions},
		Rows: [][]string{
			{"api-gateway-7d9f4c8b6d", "2", "2", "2", "6d"},
			{"auth-service-5c7b9d4f8", "1", "1", "1", "14d"},
			{"billing-worker-6f8d9c5b7", "1", "1", "0", "12d"},
			{"payment-api-9d7c8f6b5", "2", "2", "1", "2d"},
			{"web-frontend-6b8c7d9f5", "3", "3", "3", "1d"},
			{"web-frontend-5f7a9c2e1", "0", "0", "0", "9d"},
		},
		Extra: []nsRow{
			{"kube-system", []string{"coredns-6d4b75cb6d", "2", "2", "2", "128d"}},
			{"staging", []string{"checkout-api-77b9d5c4f", "2", "2", "1", "5d"}},
		},
	},
	{
		Kind: domain.Kind{Key: "statefulsets", Name: "StatefulSets", Short: "sts", Group: "Workloads", Namespaced: true,
			Cols: []string{"NAME", "READY", "IMAGE", "AGE"}, Allowed: wlActions},
		Rows: [][]string{
			{"cache-redis", "2/2", "redis:7.4-alpine", "62d"},
			{"kafka", "3/3", "bitnami/kafka:3.9.0", "180d"},
			{"postgres", "1/1", "postgres:16.4", "180d"},
		},
	},
	{
		Kind: domain.Kind{Key: "daemonsets", Name: "DaemonSets", Short: "ds", Group: "Workloads", Namespaced: true,
			Cols: []string{"NAME", "DESIRED", "READY", "AGE"}, Allowed: daemonSetActions},
		Rows: [][]string{
			{"fluent-bit", "3", "3", "128d"},
			{"node-exporter", "3", "3", "128d"},
		},
	},
	{
		Kind: domain.Kind{Key: "jobs", Name: "Jobs", Short: "job", Group: "Workloads", Namespaced: true,
			Cols: []string{"NAME", "COMPLETIONS", "DURATION", "AGE"}, Allowed: []string{domain.ADescribe, domain.AYAML, domain.ALogs, domain.ADelete}},
		Rows: [][]string{
			{"migrate-db-29341", "1/1", "42s", "51m"},
			{"report-nightly-29338", "1/1", "6m12s", "1d"},
		},
	},
	{
		Kind: domain.Kind{Key: "cronjobs", Name: "CronJobs", Short: "cj", Group: "Workloads", Namespaced: true,
			Cols: []string{"NAME", "SCHEDULE", "SUSPEND", "LAST SCHEDULE", "AGE"}, Allowed: basicActions},
		Rows: [][]string{
			{"report-nightly", "0 18 * * *", "False", "7h", "90d"},
			{"cleanup-tmp", "*/30 * * * *", "False", "12m", "90d"},
		},
	},
	{
		Kind: domain.Kind{Key: "hpas", Name: "HPAs", Short: "hpa", Group: "Workloads", Namespaced: true,
			Cols: []string{"NAME", "REFERENCE", "TARGETS", "MIN", "MAX", "REPLICAS", "AGE"}, Allowed: basicActions},
		Rows: [][]string{
			{"api-gateway", "Deployment/api-gateway", "cpu: 41%/70%", "2", "10", "2", "48d"},
			{"web-frontend", "Deployment/web-frontend", "cpu: 88%/70%", "3", "12", "5", "9d"},
			{"payment-api", "Deployment/payment-api", "cpu: <unknown>/60%", "1", "6", "2", "77d"},
		},
		Extra: []nsRow{
			{"staging", []string{"checkout-api", "Deployment/checkout-api", "cpu: 12%/70%", "1", "4", "1", "5d"}},
		},
	},
	{
		Kind: domain.Kind{Key: "services", Name: "Services", Short: "svc", Group: "Network", Namespaced: true,
			Cols: []string{"NAME", "TYPE", "CLUSTER-IP", "PORTS", "AGE"}, Allowed: []string{domain.ADescribe, domain.AYAML, domain.APortFwd, domain.AEdit, domain.ADelete}},
		Rows: [][]string{
			{"api-gateway", "ClusterIP", "10.96.31.10", "80/TCP", "48d"},
			{"cache-redis", "Headless", "None", "6379/TCP", "62d"},
			{"payment-api", "ClusterIP", "10.96.14.77", "8080/TCP", "77d"},
			{"web-admin", "NodePort", "10.96.7.140", "8080:30080/TCP", "21d"},
			{"web-frontend", "LoadBalancer", "10.96.4.201", "80:31380/TCP", "9d"},
		},
		Extra: []nsRow{
			{"kube-system", []string{"kube-dns", "ClusterIP", "10.96.0.10", "53/UDP,53/TCP", "128d"}},
			{"monitoring", []string{"grafana", "ClusterIP", "10.96.55.2", "80/TCP", "62d"}},
		},
	},
	{
		Kind: domain.Kind{Key: "endpoints", Name: "Endpoints", Short: "ep", Group: "Network", Namespaced: true,
			Cols: []string{"NAME", "ENDPOINTS", "AGE"}, Allowed: basicActions},
		Rows: [][]string{
			{"api-gateway", "10.244.2.117:8080,10.244.1.64:8080", "48d"},
			{"cache-redis", "10.244.1.31:6379,10.244.2.88:6379", "62d"},
			{"payment-api", "10.244.2.19:8080", "77d"},
			{"web-frontend", "10.244.1.12:80,10.244.3.7:80,10.244.2.55:80", "9d"},
		},
		Extra: []nsRow{
			{"kube-system", []string{"kube-dns", "10.244.0.2:53,10.244.0.3:53", "128d"}},
		},
	},
	{
		Kind: domain.Kind{Key: "ingresses", Name: "Ingresses", Short: "ing", Group: "Network", Namespaced: true,
			Cols: []string{"NAME", "CLASS", "HOSTS", "ADDRESS", "AGE"}, Allowed: basicActions},
		Rows: [][]string{
			{"web", "nginx", "app.example.com", "10.0.9.4", "9d"},
			{"api", "nginx", "api.example.com", "10.0.9.4", "48d"},
		},
	},
	{
		Kind: domain.Kind{Key: "networkpolicies", Name: "NetworkPolicies", Short: "netpol", Group: "Network", Namespaced: true,
			Cols: []string{"NAME", "POD-SELECTOR", "AGE"}, Allowed: basicActions},
		Rows: [][]string{
			{"default-deny-ingress", "<none>", "180d"},
			{"allow-web-to-api", "app=api-gateway", "48d"},
			{"allow-metrics-scrape", "app=web-frontend", "62d"},
		},
		Extra: []nsRow{
			{"monitoring", []string{"allow-prometheus", "app=grafana", "62d"}},
		},
	},
	{
		Kind: domain.Kind{Key: "configmaps", Name: "ConfigMaps", Short: "cm", Group: "Config", Namespaced: true,
			Cols: []string{"NAME", "DATA", "AGE"}, Allowed: basicActions},
		Rows: [][]string{
			{"api-gateway-config", "6", "48d"},
			{"feature-flags", "23", "12d"},
			{"kube-root-ca.crt", "1", "180d"},
		},
		Extra: []nsRow{
			{"kube-system", []string{"coredns", "1", "128d"}},
			{"kube-system", []string{"extension-apiserver-authentication", "6", "128d"}},
		},
	},
	{
		Kind: domain.Kind{Key: "secrets", Name: "Secrets", Short: "sec", Group: "Config", Namespaced: true,
			Cols: []string{"NAME", "TYPE", "DATA", "AGE"}, Allowed: basicActions},
		Rows: [][]string{
			{"db-credentials", "Opaque", "3", "180d"},
			{"ghcr-pull", "kubernetes.io/dockerconfigjson", "1", "180d"},
			{"tls-example", "kubernetes.io/tls", "2", "44d"},
		},
		Extra: []nsRow{
			{"kube-system", []string{"bootstrap-token-abc123", "bootstrap.kubernetes.io/token", "5", "128d"}},
		},
	},
	{
		Kind: domain.Kind{Key: "resourcequotas", Name: "ResourceQuotas", Short: "quota", Group: "Config", Namespaced: true,
			Cols: []string{"NAME", "REQUEST", "LIMIT", "AGE"}, Allowed: basicActions},
		Rows: [][]string{
			{"compute-quota", "cpu: 4200m/16, memory: 12Gi/32Gi", "cpu: 8/32, memory: 24Gi/64Gi", "180d"},
			{"object-quota", "-", "-", "180d"},
		},
		Extra: []nsRow{
			{"staging", []string{"compute-quota", "cpu: 900m/8, memory: 3Gi/16Gi", "cpu: 2/16, memory: 6Gi/32Gi", "77d"}},
		},
	},
	{
		Kind: domain.Kind{Key: "limitranges", Name: "LimitRanges", Short: "limits", Group: "Config", Namespaced: true,
			Cols: []string{"NAME", "LIMITS", "AGE"}, Allowed: basicActions},
		Rows: [][]string{
			{"default-limits", "Container", "180d"},
			{"pvc-limits", "PersistentVolumeClaim", "128d"},
		},
		Extra: []nsRow{
			{"staging", []string{"default-limits", "Container,Pod", "77d"}},
		},
	},
	{
		Kind: domain.Kind{Key: "pdbs", Name: "PDBs", Short: "pdb", Group: "Config", Namespaced: true,
			Cols: []string{"NAME", "MIN AVAILABLE", "MAX UNAVAILABLE", "ALLOWED", "AGE"}, Allowed: basicActions},
		Rows: [][]string{
			{"api-gateway", "1", "N/A", "1", "48d"},
			{"cache-redis", "2", "N/A", "0", "62d"},
			{"web-frontend", "N/A", "25%", "1", "9d"},
		},
		Extra: []nsRow{
			{"kube-system", []string{"coredns", "1", "N/A", "1", "128d"}},
		},
	},
	{
		Kind: domain.Kind{Key: "pvcs", Name: "PVCs", Short: "pvc", Group: "Storage", Namespaced: true,
			Cols: []string{"NAME", "STATUS", "CAPACITY", "STORAGECLASS", "AGE"}, Allowed: basicActions},
		Rows: [][]string{
			{"data-cache-redis-0", "Bound", "10Gi", "gp3", "62d"},
			{"data-cache-redis-1", "Bound", "10Gi", "gp3", "62d"},
			{"data-postgres-0", "Bound", "100Gi", "gp3", "180d"},
		},
	},
	{
		Kind: domain.Kind{Key: "pvs", Name: "PVs", Short: "pv", Group: "Storage", Namespaced: false,
			Cols: []string{"NAME", "CAPACITY", "ACCESS", "RECLAIM", "STATUS", "CLAIM", "STORAGECLASS", "AGE"}, Allowed: basicActions},
		Rows: [][]string{
			{"pvc-0f1a2b3c", "10Gi", "RWO", "Delete", "Bound", "default/data-cache-redis-0", "gp3", "62d"},
			{"pvc-4d5e6f70", "10Gi", "RWO", "Delete", "Bound", "default/data-cache-redis-1", "gp3", "62d"},
			{"pvc-89ab0cde", "100Gi", "RWO", "Retain", "Bound", "default/data-postgres-0", "gp3", "180d"},
			{"pv-archive-cold", "500Gi", "RWX", "Retain", "Available", "<none>", "efs-sc", "128d"},
			{"pv-orphaned-logs", "20Gi", "RWO", "Retain", "Released", "staging/logs-old", "gp2", "94d"},
		},
	},
	{
		Kind: domain.Kind{Key: "storageclasses", Name: "StorageClasses", Short: "sc", Group: "Storage", Namespaced: false,
			Cols: []string{"NAME", "DEFAULT", "PROVISIONER", "RECLAIM", "BINDING", "AGE"}, Allowed: basicActions},
		Rows: [][]string{
			{"gp3", "true", "ebs.csi.aws.com", "Delete", "WaitForFirstConsumer", "180d"},
			{"gp2", "-", "kubernetes.io/aws-ebs", "Delete", "Immediate", "180d"},
			{"efs-sc", "-", "efs.csi.aws.com", "Retain", "Immediate", "128d"},
		},
	},
	{
		Kind: domain.Kind{Key: "serviceaccounts", Name: "ServiceAccounts", Short: "sa", Group: "RBAC", Namespaced: true,
			Cols: []string{"NAME", "SECRETS", "AGE"}, Allowed: basicActions},
		Rows: [][]string{
			{"default", "0", "180d"},
			{"api-gateway", "1", "48d"},
			{"payment-api", "1", "77d"},
		},
		Extra: []nsRow{
			{"kube-system", []string{"coredns", "0", "128d"}},
			{"argocd", []string{"argocd-application-controller", "1", "90d"}},
		},
	},
	{
		Kind: domain.Kind{Key: "roles", Name: "Roles", Short: "role", Group: "RBAC", Namespaced: true,
			Cols: []string{"NAME", "RULES", "AGE"}, Allowed: basicActions},
		Rows: [][]string{
			{"config-reader", "2", "48d"},
			{"secret-reader", "1", "77d"},
		},
		Extra: []nsRow{
			{"kube-system", []string{"extension-apiserver-authentication-reader", "1", "180d"}},
			{"argocd", []string{"argocd-application-controller", "6", "90d"}},
		},
	},
	{
		Kind: domain.Kind{Key: "rolebindings", Name: "RoleBindings", Short: "rb", Group: "RBAC", Namespaced: true,
			Cols: []string{"NAME", "ROLE", "SUBJECTS", "AGE"}, Allowed: basicActions},
		Rows: [][]string{
			{"config-reader", "Role/config-reader", "api-gateway", "48d"},
			{"secret-reader", "Role/secret-reader", "payment-api", "77d"},
		},
		Extra: []nsRow{
			{"argocd", []string{"argocd-application-controller", "Role/argocd-application-controller", "argocd-application-controller", "90d"}},
		},
	},
	{
		Kind: domain.Kind{Key: "clusterroles", Name: "ClusterRoles", Short: "crole", Group: "RBAC", Namespaced: false,
			Cols: []string{"NAME", "RULES", "AGE"}, Allowed: basicActions},
		Rows: [][]string{
			{"cluster-admin", "2", "180d"},
			{"edit", "34", "180d"},
			{"view", "27", "180d"},
			{"system:node", "12", "180d"},
			{"prometheus", "5", "128d"},
		},
	},
	{
		Kind: domain.Kind{Key: "clusterrolebindings", Name: "ClusterRoleBindings", Short: "crb", Group: "RBAC", Namespaced: false,
			Cols: []string{"NAME", "ROLE", "SUBJECTS", "AGE"}, Allowed: basicActions},
		Rows: [][]string{
			{"cluster-admin", "ClusterRole/cluster-admin", "system:masters", "180d"},
			{"platform-oncall", "ClusterRole/edit", "sre,platform +2 more", "94d"},
			{"prometheus", "ClusterRole/prometheus", "prometheus", "128d"},
			{"system:node", "ClusterRole/system:node", "<none>", "180d"},
		},
	},
	{
		// Rows are built dynamically from clusterNodes by Source.Rows so
		// cordon state (SchedulingDisabled) reflects live toggles.
		Kind: domain.Kind{Key: "nodes", Name: "Nodes", Short: "no", Group: "Cluster", Namespaced: false,
			Cols: []string{"NAME", "STATUS", "ROLES", "VERSION", "CPU%", "MEM%", "AGE"}, Allowed: nodeActions},
	},
	{
		Kind: domain.Kind{Key: "namespaces", Name: "Namespaces", Short: "ns", Group: "Cluster", Namespaced: false,
			Cols: []string{"NAME", "STATUS", "PODS", "AGE"}, Allowed: []string{domain.ADescribe, domain.AYAML, domain.ADelete}},
		Rows: [][]string{
			{"default", "Active", "14", "180d"},
			{"kube-system", "Active", "22", "180d"},
			{"monitoring", "Active", "9", "128d"},
			{"staging", "Active", "31", "77d"},
			{"argocd", "Active", "6", "90d"},
			{"cert-manager", "Active", "3", "180d"},
		},
	},
	{
		Kind: domain.Kind{Key: "events", Name: "Events", Short: "ev", Group: "Cluster", Namespaced: true,
			Cols: []string{"TYPE", "REASON", "OBJECT", "MESSAGE", "AGE"}, Allowed: []string{domain.ADescribe}},
		Rows: [][]string{
			{"Warning", "BackOff", "pod/billing-worker-6f8d9c5b7-qq91x", "Back-off restarting failed container", "31s"},
			{"Warning", "FailedScheduling", "pod/payment-api-9d7c8f6b5-wr3nc", "0/3 nodes available: insufficient cpu", "4m"},
			{"Normal", "Pulled", "pod/web-frontend-6b8c7d9f5-c8trq", "Container image already present on machine", "1d"},
			{"Normal", "Scheduled", "pod/migrate-db-29341-8kdlp", "Successfully assigned default/migrate-db", "51m"},
		},
	},
	{
		Kind: domain.Kind{Key: "crds", Name: "CRDs", Short: "crd", Group: "Custom Resources", Namespaced: false,
			Cols: []string{"NAME", "GROUP", "VERSION", "SCOPE", "KIND", "AGE"}, Allowed: basicActions},
		Rows: [][]string{
			{"certificates.cert-manager.io", "cert-manager.io", "v1", "Namespaced", "Certificate", "180d"},
			{"clusterissuers.cert-manager.io", "cert-manager.io", "v1", "Cluster", "ClusterIssuer", "180d"},
			{"applications.argoproj.io", "argoproj.io", "v1alpha1", "Namespaced", "Application", "90d"},
			{"appprojects.argoproj.io", "argoproj.io", "v1alpha1", "Namespaced", "AppProject", "90d"},
			{"prometheuses.monitoring.coreos.com", "monitoring.coreos.com", "v1", "Namespaced", "Prometheus", "128d"},
			{"servicemonitors.monitoring.coreos.com", "monitoring.coreos.com", "v1", "Namespaced", "ServiceMonitor", "128d"},
		},
	},
	{
		// Instances of the CRDs above. Nothing lives in "default" here (real
		// clusters rarely put operator-managed CRs there), so :ns default
		// shows zero rows — switch to :ns all or a specific namespace
		// (argocd, cert-manager, monitoring) to see them via Extra.
		Kind: domain.Kind{Key: "customresources", Name: "Custom Resources", Short: "cr", Group: "Custom Resources", Namespaced: true,
			Cols: []string{"NAME", "KIND", "AGE"}, Allowed: []string{domain.ADescribe, domain.AYAML, domain.AEdit, domain.ADelete}},
		Extra: []nsRow{
			{"argocd", []string{"my-app", "Application", "40d"}},
			{"argocd", []string{"platform-svc", "Application", "120d"}},
			{"cert-manager", []string{"web-tls", "Certificate", "44d"}},
			{"cert-manager", []string{"api-tls", "Certificate", "12d"}},
			{"monitoring", []string{"k8s-prometheus", "Prometheus", "128d"}},
			{"-", []string{"letsencrypt-prod", "ClusterIssuer", "180d"}},
		},
	},
}

func findResource(resources []resourceDef, key string) *resourceDef {
	for i := range resources {
		if resources[i].Key == key {
			return &resources[i]
		}
	}
	return nil
}

func cloneRows(rows [][]string) [][]string {
	out := make([][]string, len(rows))
	for i := range rows {
		out[i] = append([]string(nil), rows[i]...)
	}
	return out
}

// cloneResourceFixtures gives every demo Source a completely independent
// dataset. Delete and Scale are real mutations in demo mode; pointing a new
// Source at the package fixture would otherwise leak those changes into every
// later source (and every later test) in the same process.
func cloneResourceFixtures() []resourceDef {
	out := make([]resourceDef, len(resourceFixtures))
	for i, fixture := range resourceFixtures {
		out[i] = fixture
		out[i].Cols = append([]string(nil), fixture.Cols...)
		out[i].Allowed = append([]string(nil), fixture.Allowed...)
		out[i].Rows = cloneRows(fixture.Rows)
		out[i].Extra = make([]nsRow, len(fixture.Extra))
		for j, extra := range fixture.Extra {
			out[i].Extra[j] = nsRow{NS: extra.NS, Row: append([]string(nil), extra.Row...)}
		}
	}
	return out
}

// visible returns the columns and rows for r as seen under namespace ns.
func visible(r *resourceDef, ns string) (cols []string, rows [][]string) {
	if !r.Namespaced {
		return r.Cols, r.Rows
	}
	switch ns {
	case "", "default":
		return r.Cols, r.Rows
	case domain.AllNamespaces:
		cols = withNamespaceCol(r.Cols)
		for _, row := range r.Rows {
			rows = append(rows, prependCol("default", row))
		}
		for _, e := range r.Extra {
			rows = append(rows, prependCol(e.NS, e.Row))
		}
		return cols, rows
	default:
		for _, e := range r.Extra {
			if e.NS == ns {
				rows = append(rows, e.Row)
			}
		}
		return r.Cols, rows
	}
}

func withNamespaceCol(cols []string) []string {
	if len(cols) > 0 && cols[0] == "NAMESPACE" {
		return cols
	}
	out := make([]string, 0, len(cols)+1)
	out = append(out, "NAMESPACE")
	return append(out, cols...)
}

func prependCol(v string, row []string) []string {
	out := make([]string, 0, len(row)+1)
	out = append(out, v)
	return append(out, row...)
}
