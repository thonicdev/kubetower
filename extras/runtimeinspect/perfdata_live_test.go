package runtimeinspect

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/thonicdev/kubetower/extension"
)

// Against real JVMs, when KT_TEST_PERF names them: the route's two argv run
// as Host.Exec would run them, in a JRE with no jcmd, and the JVM is read
// with no signal: its output holds no thread dump, and it never restarted.
// Skipped otherwise; the fakes hold the rest.
//
// KT_TEST_PERF is `context/namespace`, where pods labelled app=jre
// (eclipse-temurin:21-jre running jdk.httpserver) and app=noperf (the same
// with -XX:-UsePerfData) run:
//
//	KT_TEST_PERF=kind-kubetower/perf-demo go test ./extras/runtimeinspect/ -run LivePerf -v
func TestLivePerfData(t *testing.T) {
	where := os.Getenv("KT_TEST_PERF")
	if where == "" {
		t.Skip("KT_TEST_PERF names no JVM pods")
	}
	context, namespace, _ := strings.Cut(where, "/")
	kubectl := func(args ...string) ([]byte, error) {
		return exec.Command("kubectl", append([]string{"--context", context, "-n", namespace}, args...)...).Output() //nolint:gosec // a test's own fixed arguments
	}
	podOf := func(app string) string {
		name, err := kubectl("get", "pod", "-l", "app="+app, "-o", "jsonpath={.items[0].metadata.name}")
		if err != nil || len(name) == 0 {
			t.Fatalf("no pod app=%s: %v", app, err)
		}
		return string(name)
	}
	run := func(pod, path string) []byte {
		argv, err := perfArgv(path, nil)
		if err != nil {
			t.Fatal(err)
		}
		out, err := kubectl(append([]string{"exec", pod, "-c", "app", "--"}, argv...)...)
		if err != nil {
			t.Fatalf("%s: %v", argv[0], err)
		}
		return out
	}

	t.Run("jre", func(t *testing.T) {
		pod := podOf("jre")
		if _, err := kubectl("exec", pod, "-c", "app", "--", "jcmd", "-l"); err == nil {
			t.Fatal("jcmd ran in an image that should have none")
		}
		listed := parsePerfListing(string(run(pod, "")), false)
		if len(listed.files) != 1 || !listed.java[1] {
			t.Fatalf("listed %+v", listed)
		}
		c, err := parsePerfData(run(pod, listed.files[1]))
		if err != nil {
			t.Fatal(err)
		}
		heap, rt := c.heap(), c.runtime()
		gc, ok := c.gc()
		if !heap.Recognised || heap.Max < 60<<20 || !ok || rt.ThreadsLive == nil || rt.Uptime == nil {
			t.Errorf("heap %+v, gc %+v %v, runtime %+v", heap, gc, ok, rt)
		}
		t.Logf("%s: %s, heap %d/%d/%d B, %d collectors, %d threads, up %.0f s", listed.files[1], c.strings[perfPolicy],
			heap.Used, heap.Committed, heap.Max, len(gc.Collectors), *rt.ThreadsLive, *rt.Uptime)

		logs, err := kubectl("logs", pod, "-c", "app")
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(logs), "Full thread dump") {
			t.Error("the JVM printed a thread dump: it was sent SIGQUIT")
		}
		restarts, err := kubectl("get", "pod", pod, "-o", "jsonpath={.status.containerStatuses[0].restartCount}")
		if err != nil || string(restarts) != "0" {
			t.Errorf("restarts %q, %v", restarts, err)
		}
	})

	// KT_TEST_PERF_TOOLS names a running tool container (purpose jvm,
	// busybox, the target's user) beside the pod labelled app=distro, a
	// distroless JVM with no sh: the route's two wrapped argv run in it.
	t.Run("tools", func(t *testing.T) {
		tools := os.Getenv("KT_TEST_PERF_TOOLS")
		if tools == "" {
			t.Skip("KT_TEST_PERF_TOOLS names no tool container")
		}
		pod := podOf("distro")
		if _, err := kubectl("exec", pod, "-c", "app", "--", "sh", "-c", "true"); err == nil {
			t.Fatal("sh ran in an image that should have none")
		}
		tc := &extension.ToolContainer{Name: tools, Budget: extension.ToolBudgets[extension.ToolsJVM]}
		in := func(path string) []byte {
			argv, err := perfArgv(path, tc)
			if err != nil {
				t.Fatal(err)
			}
			if !extension.IsToolCommand(extension.ToolsJVM, argv) {
				t.Fatalf("%q is not bounded", argv)
			}
			out, err := kubectl(append([]string{"exec", pod, "-c", tools, "--"}, argv...)...)
			if err != nil {
				t.Fatalf("%s: %v", argv[len(argv)-2], err)
			}
			return out
		}
		listed := parsePerfListing(string(in("")), true)
		if len(listed.files) != 1 || !listed.java[1] {
			t.Fatalf("listed %+v", listed)
		}
		c, err := parsePerfData(in(listed.files[1]))
		if err != nil {
			t.Fatal(err)
		}
		heap, rt := c.heap(), c.runtime()
		if !heap.Recognised || rt.ThreadsLive == nil || rt.Uptime == nil {
			t.Errorf("heap %+v, runtime %+v", heap, rt)
		}
		t.Logf("%s through %s: %s, heap %d/%d B, %d threads", listed.files[1], tools, c.strings[perfPolicy],
			heap.Used, heap.Max, *rt.ThreadsLive)
		restarts, err := kubectl("get", "pod", pod, "-o", "jsonpath={.status.containerStatuses[0].restartCount}")
		if err != nil || string(restarts) != "0" {
			t.Errorf("restarts %q, %v", restarts, err)
		}
	})

	t.Run("noperf", func(t *testing.T) {
		listed := parsePerfListing(string(run(podOf("noperf"), "")), false)
		if len(listed.files) != 0 || !listed.java[1] {
			t.Errorf("listed %+v: want no file and a java", listed)
		}
	})
}
