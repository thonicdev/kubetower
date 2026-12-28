package overview

import (
	"context"
	"fmt"

	autoscalingv2 "k8s.io/api/autoscaling/v2"
	corev1 "k8s.io/api/core/v1"
	policyv1 "k8s.io/api/policy/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/thonicdev/kubetower/internal/access"
	"github.com/thonicdev/kubetower/internal/cluster"
	"github.com/thonicdev/kubetower/internal/resources"
)

// ConfigurationGroup reads the page of the menu's Configuration heading: the
// quotas used up, the autoscalers that cannot scale or have no room left, and the
// budgets that allow no disruption. Everything else is a count, from metadata: no
// Secret and no ConfigMap is read.
func ConfigurationGroup(ctx context.Context, gate *access.Gate, client *cluster.Client, scope resources.Scope, kinds []GroupKind) (Group, error) {
	var (
		quotas  []corev1.ResourceQuota
		scalers []autoscalingv2.HorizontalPodAutoscaler
		budgets []policyv1.PodDisruptionBudget
	)
	g, err := readGroup(ctx, gate, client, scope, kinds, func(r resources.Reader, ns string) map[string]groupList {
		return map[string]groupList{
			"resourcequotas": shown(&quotas, scope, func(q *corev1.ResourceQuota) string { return q.Namespace },
				func() ([]corev1.ResourceQuota, access.Visible, error) {
					return resources.Listed(ctx, r, resources.InNamespace("", "v1", "resourcequotas", ns), all(),
						r.Clients.CoreV1().ResourceQuotas(ns).List, func(l *corev1.ResourceQuotaList) []corev1.ResourceQuota { return l.Items })
				}),
			"horizontalpodautoscalers": shown(&scalers, scope, func(h *autoscalingv2.HorizontalPodAutoscaler) string { return h.Namespace },
				func() ([]autoscalingv2.HorizontalPodAutoscaler, access.Visible, error) {
					return resources.Listed(ctx, r, resources.InNamespace("autoscaling", "v2", "horizontalpodautoscalers", ns), all(),
						r.Clients.AutoscalingV2().HorizontalPodAutoscalers(ns).List,
						func(l *autoscalingv2.HorizontalPodAutoscalerList) []autoscalingv2.HorizontalPodAutoscaler {
							return l.Items
						})
				}),
			"poddisruptionbudgets": shown(&budgets, scope, func(p *policyv1.PodDisruptionBudget) string { return p.Namespace },
				func() ([]policyv1.PodDisruptionBudget, access.Visible, error) {
					return resources.Listed(ctx, r, resources.InNamespace("policy", "v1", "poddisruptionbudgets", ns), all(),
						r.Clients.PolicyV1().PodDisruptionBudgets(ns).List,
						func(l *policyv1.PodDisruptionBudgetList) []policyv1.PodDisruptionBudget { return l.Items })
				}),
		}
	})
	if err != nil {
		return Group{}, err
	}
	g.answered("resourcequotas", func(t *GroupTile) []Trouble {
		found := quotaTrouble(quotas)
		t.Total, t.Wrong = len(quotas), byWord(found, rowWord)
		return found
	})
	g.answered("horizontalpodautoscalers", func(t *GroupTile) []Trouble {
		var found []Trouble
		for i := range scalers {
			if row, wrong := scalerTrouble(&scalers[i]); wrong {
				since := row.Since
				found = append(found, dated(row, since, g.Collected))
			}
		}
		t.Total, t.Wrong = len(scalers), byWord(found, rowWord)
		return found
	})
	g.answered("poddisruptionbudgets", func(t *GroupTile) []Trouble {
		var found []Trouble
		for i := range budgets {
			if row, wrong := budgetTrouble(&budgets[i]); wrong {
				since := row.Since
				found = append(found, dated(row, since, g.Collected))
			}
		}
		t.Total, t.Wrong = len(budgets), byWord(found, rowWord)
		return found
	})
	return g.done(), nil
}

// rowWord is what a tile counts a row by.
func rowWord(row Trouble) string { return row.Word }

// quotaTrouble is one row per quota with something used up, saying the first.
func quotaTrouble(quotas []corev1.ResourceQuota) []Trouble {
	var out []Trouble
	for i := range quotas {
		full := resources.QuotaFull(&quotas[i])
		if len(full) == 0 {
			continue
		}
		detail := full[0]
		if len(full) > 1 {
			detail = fmt.Sprintf("%s, and %d more", detail, len(full)-1)
		}
		out = append(out, Trouble{Kind: "ResourceQuota", Namespace: quotas[i].Namespace, Name: quotas[i].Name,
			Word: "full", Detail: detail, Class: ClassBad})
	}
	return out
}

func scalerTrouble(h *autoscalingv2.HorizontalPodAutoscaler) (Trouble, bool) {
	row := Trouble{Kind: "HorizontalPodAutoscaler", Namespace: h.Namespace, Name: h.Name}
	if reason, since := resources.HPAStuck(h); reason != "" {
		row.Word, row.Detail, row.Class, row.Since = "not scaling", reason, ClassBad, since
		return row, true
	}
	over, since, limited := resources.HPAAtMaximum(h)
	if !limited {
		return Trouble{}, false
	}
	row.Word, row.Class, row.Since = "at maximum", ClassWarn, since
	row.Detail = fmt.Sprintf("%d of %d replicas", h.Status.CurrentReplicas, h.Spec.MaxReplicas)
	if over != "" {
		row.Detail += " · " + over
	}
	return row, true
}

// budgetTrouble is a budget a drain would wait on. One that covers no pod holds
// nothing back, and one not reconciled yet has said nothing.
func budgetTrouble(p *policyv1.PodDisruptionBudget) (Trouble, bool) {
	if p.Status.DisruptionsAllowed > 0 || p.Status.ExpectedPods == 0 || p.Status.ObservedGeneration < p.Generation {
		return Trouble{}, false
	}
	row := Trouble{Kind: "PodDisruptionBudget", Namespace: p.Namespace, Name: p.Name, Word: "allow none", Class: ClassWarn,
		Detail: fmt.Sprintf("%d healthy, %d required", p.Status.CurrentHealthy, p.Status.DesiredHealthy)}
	for _, c := range p.Status.Conditions {
		if c.Type == policyv1.DisruptionAllowedCondition && c.Status == metav1.ConditionFalse {
			row.Since = c.LastTransitionTime.Time
		}
	}
	return row, true
}
