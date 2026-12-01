package fieldpath

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/thonicdev/kubetower/internal/resources"
)

// deployment is a fictional Deployment as a dynamic client returns it: two
// containers, a readiness probe on one, an environment on the first.
func deployment(name string, probes ...bool) map[string]any {
	containers := []any{}
	for i, probed := range probes {
		container := map[string]any{
			"name":            []string{"app", "envoy", "sidecar"}[i],
			"image":           "registry.example/" + name + ":1.0",
			"imagePullPolicy": []string{"IfNotPresent", "Always", "IfNotPresent"}[i],
		}
		if i == 0 {
			container["env"] = []any{
				map[string]any{"name": "MODE", "value": "fictional"},
				map[string]any{"name": "LEVEL", "value": "info"},
			}
		}
		if probed {
			container["readinessProbe"] = map[string]any{"httpGet": map[string]any{"path": "/ready", "port": int64(8080)}}
		}
		containers = append(containers, container)
	}
	return map[string]any{
		"apiVersion": "apps/v1",
		"kind":       "Deployment",
		"metadata": map[string]any{
			"name":      name,
			"namespace": "shop",
			"labels":    map[string]any{"app.kubernetes.io/name": name, "tier": "web"},
			"managedFields": []any{
				map[string]any{"manager": "kubectl"},
			},
		},
		"spec": map[string]any{
			"replicas": int64(2),
			"template": map[string]any{
				"spec": map[string]any{"containers": containers},
			},
		},
	}
}

const containers = ".spec.template.spec.containers"

func cell(t *testing.T, spec string, object map[string]any) resources.Cell {
	t.Helper()
	field, err := Parse(spec)
	if err != nil {
		t.Fatalf("Parse(%q): %v", spec, err)
	}
	return field.Cell(object, time.Now())
}

func TestValueJoinsTheValuesOnceEach(t *testing.T) {
	got := cell(t, "value:"+containers+"[*].imagePullPolicy", deployment("web", false, false, false))
	if got.Text != "IfNotPresent, Always" {
		t.Errorf("value = %q, want each value once, in order: %q", got.Text, "IfNotPresent, Always")
	}
	if got := cell(t, "value:.spec.replicas", deployment("web", false)); got.Text != "2" || got.Value != 2 {
		t.Errorf("a number = %+v, want text 2 and sort value 2", got)
	}
}

func TestAMissingFieldIsTheDashNeverAnError(t *testing.T) {
	for _, spec := range []string{
		"value:.spec.paused",
		"count:" + containers + "[*].envFrom",
		"present:.spec.strategy",
		"present:" + containers + "[*].livenessProbe",
		"per-container:" + containers + "[*].workingDir",
	} {
		if got := cell(t, spec, deployment("web", true)); got.Text != Missing || got.Class != "" {
			t.Errorf("%s = %+v, want the em dash with no grade", spec, got)
		}
	}
}

func TestCountIsTheTotalOverEveryContainer(t *testing.T) {
	got := cell(t, "count:"+containers+"[*].env", deployment("web", false, false))
	if got.Text != "2" || got.Value != 2 {
		t.Errorf("count = %+v, want 2", got)
	}
	if got := cell(t, "count:.metadata.labels", deployment("web", false)); got.Text != "2" {
		t.Errorf("a map's count = %q, want its two keys", got.Text)
	}
}

func TestPresentUnderContainers(t *testing.T) {
	spec := "present:" + containers + "[*].readinessProbe"
	all := cell(t, spec, deployment("web", true, true))
	if all.Text != "✓" || all.Class != resources.ClassOK {
		t.Errorf("every container probed = %+v, want ✓ ok", all)
	}
	some := cell(t, spec, deployment("web", true, false))
	if some.Text != "1/2" || some.Class != resources.ClassWarn {
		t.Errorf("one of two probed = %+v, want 1/2 warn", some)
	}
	if some.Hint != "app: ✓\nenvoy: —" {
		t.Errorf("hint = %q, want each container named", some.Hint)
	}
	none := cell(t, spec, deployment("web", false, false))
	if none.Text != Missing || none.Class != "" {
		t.Errorf("no container probed = %+v, want the dash", none)
	}
	top := cell(t, "present:.metadata.labels", deployment("web", false))
	if top.Text != "✓" || top.Class != resources.ClassOK {
		t.Errorf("a set field outside containers = %+v, want ✓", top)
	}
}

func TestPerContainerNamesEachContainer(t *testing.T) {
	got := cell(t, "per-container:"+containers+"[*].imagePullPolicy", deployment("web", false, false))
	if got.Text != "app: IfNotPresent, envoy: Always" {
		t.Errorf("per container = %q", got.Text)
	}
}

func TestParseRefusesWhatIsNotAField(t *testing.T) {
	for _, spec := range []string{
		"", "value", "colour:.spec", "value:spec.replicas", "value:.spec[", "value:" + strings.Repeat(".a", 200),
	} {
		if _, err := Parse(spec); !errors.Is(err, ErrField) {
			t.Errorf("Parse(%q) = %v, want ErrField", spec, err)
		}
	}
	field, err := Parse("value:{.spec.replicas}")
	if err != nil || field.Key() != "f:value:.spec.replicas" {
		t.Errorf("braces = %v %q, want the normalised key", err, field.Key())
	}
	if back, err := ParseKey(field.Key()); err != nil || back.Spec() != field.Spec() {
		t.Errorf("ParseKey round trip = %v %q", err, back.Spec())
	}
}

func TestASecretsValuesCannotBeNamed(t *testing.T) {
	for _, path := range []string{
		".data", ".data.password", ".stringData", ".data['tls.key']", "..password", ".*", "[*]",
		".metadata..data",
	} {
		if !ReadsSecretData(path) {
			t.Errorf("%q is allowed on a Secret; it could read its values", path)
		}
	}
	for _, path := range []string{".type", ".metadata.labels", ".metadata.name", ".immutable"} {
		if ReadsSecretData(path) {
			t.Errorf("%q is refused on a Secret; it reads no value of it", path)
		}
	}
}

func TestHeadingIsTheLastNamedSegment(t *testing.T) {
	for path, want := range map[string]string{
		containers + "[*].imagePullPolicy":                "imagePullPolicy",
		containers + "[*].env":                            "env",
		".status.conditions[?(@.type==\"Ready\")].status": "status",
		`.metadata.labels['app\.kubernetes\.io/name']`:    "app.kubernetes.io/name",
		".spec": "spec",
	} {
		if got := Heading(path); got != want {
			t.Errorf("Heading(%q) = %q, want %q", path, got, want)
		}
	}
}

func TestTreeIsTheUnionWithPresenceAndNoValue(t *testing.T) {
	objects := []map[string]any{deployment("a", true, false), deployment("b", false), deployment("c", true)}
	tree := Tree(objects, TreeOptions{})
	found := map[string]Node{}
	var walk func([]Node)
	walk = func(nodes []Node) {
		for _, node := range nodes {
			found[node.Path] = node
			walk(node.Children)
		}
	}
	walk(tree)

	probe := found[containers+"[*].readinessProbe"]
	if probe.Seen != 2 || probe.Type != TypeObject {
		t.Errorf("readinessProbe = %+v, want seen on 2 of 3 objects, an object", probe)
	}
	if got := found[containers]; got.Type != TypeArray || got.Seen != 3 {
		t.Errorf("containers = %+v, want an array on all 3", got)
	}
	if got := found[".spec.replicas"]; got.Type != TypeInteger {
		t.Errorf("replicas = %+v, want an integer", got)
	}
	if got := found[".metadata.labels"]; got.Type != TypeMap {
		t.Errorf("labels = %+v, want a map", got)
	}
	key := `.metadata.labels['app\.kubernetes\.io/name']`
	if _, ok := found[key]; !ok {
		t.Errorf("a label key with dots is not in the tree as %s", key)
	} else if got := cell(t, "value:"+key, objects[0]); got.Text != "a" {
		t.Errorf("the tree's path for a dotted key reads %q, want the label's value", got.Text)
	}
	if _, ok := found[".metadata.managedFields"]; ok {
		t.Error("managedFields is in the tree")
	}
	if tree[0].Name != "apiVersion" || tree[2].Name != "metadata" {
		t.Errorf("top level = %s, %s..., want kubectl's order", tree[0].Name, tree[1].Name)
	}
}

func TestASecretsTreeHasNoDataKeys(t *testing.T) {
	secret := map[string]any{
		"type":       "Opaque",
		"data":       map[string]any{"password": "c2VjcmV0"},
		"stringData": map[string]any{"token": "fictional"},
		"metadata":   map[string]any{"name": "creds"},
	}
	for _, node := range Tree([]map[string]any{secret}, TreeOptions{Secret: true}) {
		if node.Name == "data" || node.Name == "stringData" {
			t.Errorf("a Secret's tree has %s", node.Name)
		}
	}
}

func TestTreeIsBounded(t *testing.T) {
	annotations := map[string]any{}
	for i := range 500 {
		annotations[strings.Repeat("k", 1+i%40)+string(rune('a'+i%26))+strings.Repeat("x", i)] = "v"
	}
	object := map[string]any{"metadata": map[string]any{"annotations": annotations}}
	tree := Tree([]map[string]any{object}, TreeOptions{})
	if got := len(tree[0].Children[0].Children); got > maxKeys {
		t.Errorf("one map lists %d keys, want at most %d", got, maxKeys)
	}
}

// The review of #255 found a path that closes the block it is compiled into
// and opens another: the text before the brace passed the Secret check, and
// the second block read `.data`. Every variant it reported is refused, by
// Parse and by the Secret check on its own.
func TestASecondTemplateBlockIsNeverAField(t *testing.T) {
	for _, path := range []string{
		".metadata.name}{.data.password",
		"{.metadata.name}{.data.password}",
		".metadata.name}{$.data.password",
		".type}{.data",
		".kind}{range .data}{@}{end",
		".metadata.name}{..password",
	} {
		if _, err := Parse("value:" + path); !errors.Is(err, ErrField) || !strings.Contains(err.Error(), "brace") {
			t.Errorf("Parse(value:%s) = %v, want ErrField for its brace", path, err)
		}
		if !ReadsSecretData(path) {
			t.Errorf("%q passes the Secret check", path)
		}
	}
	// An action inside the one block is not a path either.
	for _, path := range []string{".metadata.name range .data", ".type end"} {
		if _, err := Parse("value:" + path); !errors.Is(err, ErrField) {
			t.Errorf("Parse(value:%s) = %v, want ErrField", path, err)
		}
	}
	// A node anywhere in the path, not only the first segment.
	for _, path := range []string{".metadata['data']", ".metadata.annotations.*", ".metadata[?(@.data)]"} {
		if !ReadsSecretData(path) {
			t.Errorf("%q passes the Secret check; a node of it could read a value", path)
		}
	}
	if ReadsSecretData(".metadata.labels['app\\.kubernetes\\.io/name']") {
		t.Error("a label key is refused on a Secret")
	}
}

// Sixteen columns of `..spec..containers..name` over 2,000 Deployments cost
// 4.9 s a read, every refresh. A recursive descent is refused on every kind,
// wherever it sits; a path that names each step is not.
func TestARecursiveDescentIsNeverAField(t *testing.T) {
	for _, path := range []string{
		"..name", ".spec..containers..name", ".metadata.annotations..x", ".spec.template..image",
	} {
		for _, render := range Renders {
			if _, err := Parse(string(render) + ":" + path); !errors.Is(err, ErrField) || !strings.Contains(err.Error(), "recursively") {
				t.Errorf("Parse(%s:%s) = %v, want ErrField for its descent", render, path, err)
			}
		}
	}
	if _, err := Parse("value:.spec.template.spec.containers[*].name"); err != nil {
		t.Errorf("a path naming each step is refused: %v", err)
	}
	// A CRD's printer column is compiled, not parsed: one holding a descent
	// still draws.
	if text, _ := Compile("..replicas").Text(map[string]any{"spec": map[string]any{"replicas": int64(3)}}, "", time.Now()); text != "3" {
		t.Errorf("a printer column's descent draws %q, want 3", text)
	}
}

// `.spec.*.*.*.*.*.*` costs over a second a read on 2,000 Deployments: a path
// holds at most MaxWildcards wildcards, `[*]`, `[:]` and `.*` alike, and the
// tree offers no path with more.
func TestAPathHoldsAtMostTwoWildcards(t *testing.T) {
	for _, path := range []string{
		".*.*.*", ".spec.*.*.*.*.*.*", ".spec.template.spec.containers[*].*.*",
		".spec.template.spec.volumes[*].projected.sources[*].configMap.items[*].key",
	} {
		if _, err := Parse("value:" + path); !errors.Is(err, ErrField) || !strings.Contains(err.Error(), "wildcards") {
			t.Errorf("Parse(value:%s) = %v, want ErrField for its wildcards", path, err)
		}
	}
	for _, path := range []string{
		".spec.template.spec.containers[*].ports[*].containerPort", ".metadata.labels.*",
		// A `*` inside a quoted key is a name, not a wildcard.
		".spec.template.spec.containers[*].env[*].name['a*b']",
	} {
		if _, err := Parse("value:" + path); err != nil {
			t.Errorf("Parse(value:%s) = %v, want it read", path, err)
		}
	}
	pod := map[string]any{"spec": map[string]any{"volumes": []any{map[string]any{
		"name": "config",
		"projected": map[string]any{"sources": []any{map[string]any{
			"configMap": map[string]any{"name": "app", "items": []any{map[string]any{"key": "a", "path": "a"}}},
		}}},
	}}}}
	var paths []string
	var collect func(nodes []Node)
	collect = func(nodes []Node) {
		for _, node := range nodes {
			paths = append(paths, node.Path)
			collect(node.Children)
		}
	}
	collect(Tree([]map[string]any{pod}, TreeOptions{}))
	offered := false
	for _, path := range paths {
		if strings.Count(path, "*") > MaxWildcards {
			t.Errorf("the tree offers %s", path)
		}
		if _, err := Parse("count:" + path); err != nil {
			t.Errorf("the tree offers %s, which Parse refuses: %v", path, err)
		}
		if path == ".spec.volumes[*].projected.sources[*].configMap.items" {
			offered = true
		}
	}
	if !offered {
		t.Errorf("the list past the last wildcard is not offered itself: %v", paths)
	}
}

// A custom column reads one grammar, judged on the compiled nodes: fields, a
// quoted key, one index, at most two wildcards. A union of repeated names cost
// minutes a read with no `*` in it; every other node is refused too.
func TestAFieldIsReadInOneGrammarOnly(t *testing.T) {
	for _, path := range []string{
		".spec.replicas",
		".metadata.labels['app']",
		`.metadata.labels.app\.kubernetes\.io/name`,
		".spec.template.spec.containers[0].image",
		".spec.template.spec.containers[-1].image",
		".spec.template.spec.containers[*].image",
		".spec.template.spec.containers[:].image",
		".metadata.labels.*",
		`.status.conditions[?(@.type=="Ready")].status`,
		`.status.conditions[?(@.type=='Ready')].status`,
		`.spec.ports[?(@.port==443)].name`,
		`.spec.ports[?(@.weight==0.5)].name`,
		`.spec.containers[?(@.securityContext.privileged=="true")].name`,
		`.status.conditions[?(@.type=="Ready")].status.*`,
	} {
		if _, err := Parse("value:" + path); err != nil {
			t.Errorf("Parse(value:%s) = %v, want it read", path, err)
		}
	}
	for path, why := range map[string]string{
		".spec.template['spec','spec','spec']['containers','containers'][0].name": "union",
		".spec.template.spec.containers[0,0,0,0].env[0,0,0].name":                 "union",
		".spec.template.spec.containers[0:2].image":                               "slice",
		".spec.template.spec.containers[-1:].image":                               "slice",
		".spec.template.spec.containers[::2].image":                               "slice",
		".spec.template.spec.containers[:].*.*":                                   "wildcards",
		".spec.template.spec.containers[?(@.name)].image":                         "filter",
		`.spec.template.spec.containers[?(@.name!="app")].image`:                  "filter",
		`.spec.template.spec.containers[?(@.name=~"a.*")].image`:                  "JSONPath",
		`.spec.template.spec.containers[?(@.port>1)].image`:                       "filter",
		`.spec.template.spec.containers[?(@.name==@.image)].image`:                "filter",
		`.spec.template.spec.containers[?(@.ports[*].name=="http")].image`:        "filter",
		`.spec.template.spec.containers[?(@.ports[0].name=="http")].image`:        "filter",
		`.spec.template.spec.containers[?(@.name=="a" && @.image=="b")].image`:    "JSONPath",
		`.spec.template.spec.containers[?(@.name==app)].image`:                    "filter",
		`.status.conditions[?(@=="Ready")].status`:                                "filter",
		`.status.conditions[?(@.type=="Re""ady")].status`:                         "filter",
		`.status.conditions[?(@.type=="Ready".x)].status`:                         "filter",
		`.status.conditions[?(@.type=="Ready")].status[*].*`:                      "wildcards",
		`.spec.containers[*].ports[?(@.name=="http")].*`:                          "wildcards",
		".spec..image":               "recursively",
		".metadata.labels['a..b']":   "recursively",
		".metadata.name range .data": "does not read",
	} {
		_, err := Parse("value:" + path)
		if !errors.Is(err, ErrField) || !strings.Contains(err.Error(), why) {
			t.Errorf("Parse(value:%s) = %v, want ErrField naming %q", path, err, why)
		}
	}
}

// A CRD's Ready column, added as a custom column, reads the Ready condition.
func TestTheReadyConditionIsReadThroughItsFilter(t *testing.T) {
	field, err := Parse(`value:.status.conditions[?(@.type=="Ready")].status`)
	if err != nil {
		t.Fatal(err)
	}
	object := map[string]any{"status": map[string]any{"conditions": []any{
		map[string]any{"type": "Synced", "status": "False"},
		map[string]any{"type": "Ready", "status": "True"},
	}}}
	if got := field.Cell(object, time.Now()).Text; got != "True" {
		t.Errorf("Ready = %q, want True", got)
	}
}

// A key holding dots or a `*` is offered escaped, and reads as a name: no
// descent, no wildcard.
func TestAKeyWithDotsOrAStarIsReadAsAName(t *testing.T) {
	object := map[string]any{
		"metadata": map[string]any{"annotations": map[string]any{"a..b": "two dots", "x*y": "a star"}},
		// A list under a key with a `*`: its elements are one wildcard down, not two.
		"spec": map[string]any{"a*b": []any{map[string]any{"items": []any{map[string]any{"key": "deep"}}}}},
	}
	var paths []string
	var collect func(nodes []Node)
	collect = func(nodes []Node) {
		for _, node := range nodes {
			paths = append(paths, node.Path)
			collect(node.Children)
		}
	}
	collect(Tree([]map[string]any{object}, TreeOptions{}))
	read := map[string]bool{}
	for _, path := range paths {
		field, err := Parse("value:" + path)
		if err != nil {
			t.Errorf("the tree offers %s, which Parse refuses: %v", path, err)
			continue
		}
		read[field.Cell(object, time.Now()).Text] = true
	}
	if !read["two dots"] || !read["a star"] || !read["deep"] {
		t.Errorf("read %v from %v, want both annotations", read, paths)
	}
}
