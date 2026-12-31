package cluster

import (
	"bytes"
	gocontext "context"
	"errors"
	"io/fs"
	"os"
	"reflect"
	"time"

	"k8s.io/client-go/tools/clientcmd"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"
)

// Picking up a kubeconfig edited while the console runs.
//
// Reload existed; nothing called it after start-up, so an exec block corrected
// in the file kept failing until the console was quit and opened again. The
// files are polled rather than watched: an editor that saves by renaming, a
// file that appears later in a `KUBECONFIG` list and a directory that is not
// there yet all defeat a file watcher, and reading a few small files every
// couple of seconds costs nothing. Their contents are compared, not their
// modification times, which two saves inside one clock tick can share. A Retry
// reads them at once (ReloadIfChanged), so it never waits for the tick.

// WatchEvery is how often Watch reads the kubeconfig files.
const WatchEvery = 2 * time.Second

// settleFor is how long a kubeconfig that looks caught halfway through a save
// must stay so before it is believed. `kubectl config use-context` and kubectx
// truncate the file and then write it: read in between, it is empty, and every
// cluster would leave the console for one tick. A file really emptied stays
// empty, and is applied once this has passed.
const settleFor = 3 * time.Second

// fileRead is one kubeconfig file as read: its bytes, or why there were none.
type fileRead struct {
	data    []byte
	absent  bool
	problem string
}

func (f fileRead) equal(g fileRead) bool {
	return f.absent == g.absent && f.problem == g.problem && bytes.Equal(f.data, g.data)
}

// kubeconfigRead is the files and the merge made from them.
type kubeconfigRead struct {
	files []fileRead
	raw   *clientcmdapi.Config
}

// pendingRead is a read ReloadIfChanged holds back, and since when.
type pendingRead struct {
	files []fileRead
	since time.Time
}

// readFiles reads every file in the list, in order.
func readFiles(paths Kubeconfig) []fileRead {
	out := make([]fileRead, len(paths))
	for i, path := range paths {
		data, err := os.ReadFile(path)
		switch {
		case err == nil:
			out[i] = fileRead{data: data}
		case errors.Is(err, fs.ErrNotExist):
			out[i] = fileRead{absent: true}
		default:
			out[i] = fileRead{problem: err.Error()}
		}
	}
	return out
}

func sameFiles(a, b []fileRead) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !a[i].equal(b[i]) {
			return false
		}
	}
	return true
}

// errTorn is a read whose files changed while they were merged.
var errTorn = errors.New("a kubeconfig file changed while it was read")

// readAttempts bounds how often read tries for files that hold still.
const readAttempts = 3

// read reads the files, merges them, and reads them again: the merge is kept
// only if the files did not change in between, so the merge applied is always
// the merge of the bytes recorded (#153). client-go's loader reads the paths
// itself, so the bytes cannot be handed to it; checking them on both sides is
// what makes the merge theirs. A file truncated between two reads would
// otherwise apply a merge without it, recorded under bytes that still held
// it, and the next tick, seeing those bytes unchanged, would never put it
// back.
func (m *Manager) read() (kubeconfigRead, error) {
	for attempt := 0; ; attempt++ {
		files := readFiles(m.kubeconfig)
		if m.betweenReads != nil {
			m.betweenReads()
		}
		raw, err := m.kubeconfig.Load()
		if err != nil {
			return kubeconfigRead{}, err
		}
		if sameFiles(files, readFiles(m.kubeconfig)) {
			return kubeconfigRead{files: files, raw: raw}, nil
		}
		if attempt+1 >= readAttempts {
			return kubeconfigRead{}, errTorn
		}
	}
}

// readable is the merge of the files that read, each file recorded as it was
// found, with whether each fails: there, and not a kubeconfig that reads. Like
// read, it is kept only if the files held still; errTorn comes with what was
// read last, a file that moved recorded as failing, so that the next
// ReloadIfChanged finds it changed.
func (m *Manager) readable() (kubeconfigRead, []bool, error) {
	for attempt := 1; ; attempt++ {
		files := readFiles(m.kubeconfig)
		failing := make([]bool, len(files))
		var good Kubeconfig
		for i, file := range files {
			if file.absent {
				continue
			}
			if _, err := clientcmd.Load(file.data); file.problem != "" || err != nil {
				failing[i] = true
				continue
			}
			good = append(good, m.kubeconfig[i])
		}
		if m.betweenReads != nil {
			m.betweenReads()
		}
		raw := clientcmdapi.NewConfig()
		var err error
		if len(good) > 0 {
			if merged, mergeErr := good.Load(); mergeErr == nil {
				raw = merged
			} else {
				err = errTorn
			}
		}
		after := readFiles(m.kubeconfig)
		if err == nil && sameFiles(files, after) {
			return kubeconfigRead{files: files, raw: raw}, failing, nil
		}
		if attempt >= readAttempts {
			for i := range files {
				if !files[i].equal(after[i]) {
					files[i], failing[i] = fileRead{problem: errTorn.Error()}, true
				}
			}
			return kubeconfigRead{files: files, raw: raw}, failing, errTorn
		}
	}
}

// gave reports whether a file held anything of the merge.
func gave(file fileRead) bool {
	if file.absent || file.problem != "" {
		return false
	}
	config, err := clientcmd.Load(file.data)
	return err == nil && len(config.Contexts)+len(config.Clusters)+len(config.AuthInfos) > 0
}

// losesPrevious reports whether applying the files that read would take away
// what a file gave to the kubeconfig in use: one that has just broken, or the
// last that read. A file that already failed then, or was not there, gave
// nothing, and does not hold back the others.
func losesPrevious(before []fileRead, previous *clientcmdapi.Config, files []fileRead, failing []bool) bool {
	if previous == nil || len(previous.Contexts) == 0 {
		return false
	}
	reads := false
	for i, file := range files {
		if failing[i] && i < len(before) && gave(before[i]) {
			return true
		}
		reads = reads || (!failing[i] && !file.absent)
	}
	return !reads
}

// halfway reports whether a read looks like a save caught halfway: a file that
// held something and is now empty or gone (an editor that renames the
// original away before writing the new one, #153), or a kubeconfig that had
// contexts and now has none.
func halfway(before []fileRead, previous *clientcmdapi.Config, after kubeconfigRead) bool {
	for i, file := range after.files {
		if i < len(before) && len(before[i].data) > 0 && file.problem == "" && (file.absent || len(file.data) == 0) {
			return true
		}
	}
	return previous != nil && len(previous.Contexts) > 0 && len(after.raw.Contexts) == 0
}

// sameContext reports whether a context resolves to the same entries in two
// kubeconfigs: the context, its cluster and its user. A client built from one
// is then right for the other.
func sameContext(a, b *clientcmdapi.Config, name string) bool {
	if a == nil || b == nil {
		return a == b
	}
	ca, cb := a.Contexts[name], b.Contexts[name]
	if ca == nil || cb == nil {
		return false
	}
	return reflect.DeepEqual(ca, cb) &&
		reflect.DeepEqual(a.Clusters[ca.Cluster], b.Clusters[cb.Cluster]) &&
		reflect.DeepEqual(a.AuthInfos[ca.AuthInfo], b.AuthInfos[cb.AuthInfo])
}

// ReloadIfChanged re-reads the kubeconfig when its files changed since the last
// read, and reports whether it applied it.
//
// A file saved but not changed is not a reload. A file that does not parse or
// cannot be read is an error: the previous kubeconfig stays where that file
// gave something to it (losesPrevious), and the files that read are applied
// where it did not, which is true and the error. A read that looks caught halfway through a save (halfway) is held back, silently, until
// it has lasted settleFor: the write that follows replaces it first.
func (m *Manager) ReloadIfChanged() (bool, error) {
	if m.inCluster {
		return false, nil
	}
	// One at a time: the watcher's tick and a cluster's Retry would otherwise
	// apply an older read after a newer one, until the next tick (#153).
	m.reloading.Lock()
	defer m.reloading.Unlock()
	files := readFiles(m.kubeconfig)
	m.mu.RLock()
	last, previous, pending := m.files, m.raw, m.pending
	m.mu.RUnlock()
	if sameFiles(files, last) {
		if pending.files != nil {
			m.mu.Lock()
			m.pending = pendingRead{}
			m.mu.Unlock()
		}
		return false, nil
	}

	read, err := m.read()
	if errors.Is(err, errTorn) {
		// Still being written: the next tick reads it whole.
		return false, nil
	}
	if err != nil {
		some, failing, torn := m.readable()
		if torn != nil {
			return false, nil
		}
		if losesPrevious(last, previous, some.files, failing) {
			return false, err
		}
		read = some
	}
	// Beside a failure with no context in use, there is nothing to hold it back for.
	if (err == nil || (previous != nil && len(previous.Contexts) > 0)) && halfway(last, previous, read) {
		now := m.clock()
		if pending.files == nil || !sameFiles(read.files, pending.files) {
			m.mu.Lock()
			m.pending = pendingRead{files: read.files, since: now}
			m.mu.Unlock()
			return false, nil
		}
		if now.Sub(pending.since) < settleFor {
			return false, nil
		}
	}
	if m.beforeApply != nil {
		m.beforeApply()
	}
	m.apply(read)
	m.added(previous)
	return true, err
}

// OnAdded registers what is called with the contexts a reload brought, sorted.
// Registered at start-up, before Watch.
func (m *Manager) OnAdded(f func(contexts []string)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.onAdded = f
}

// added calls OnAdded's function with the contexts previous did not hold.
func (m *Manager) added(previous *clientcmdapi.Config) {
	m.mu.RLock()
	f := m.onAdded
	m.mu.RUnlock()
	if f == nil {
		return
	}
	var names []string
	for _, name := range m.Contexts() {
		if previous == nil || previous.Contexts[name] == nil {
			names = append(names, name)
		}
	}
	if len(names) > 0 {
		f(names)
	}
}

func (m *Manager) clock() time.Time {
	if m.now != nil {
		return m.now()
	}
	return time.Now()
}

// Watch calls ReloadIfChanged every interval until ctx ends, logging each
// reload and each distinct failure once.
func (m *Manager) Watch(ctx gocontext.Context, every time.Duration, logf func(string, ...any)) {
	if m.inCluster {
		return
	}
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	said := ""
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		changed, err := m.ReloadIfChanged()
		switch {
		case changed && err != nil:
			said = err.Error()
			if logf != nil {
				logf("kubeconfig changed: only the files that read are used, %d context(s): %v", len(m.Contexts()), err)
			}
		case err != nil:
			if err.Error() != said && logf != nil {
				logf("kubeconfig changed and could not be read, the previous one stays: %v", err)
			}
			said = err.Error()
		case changed:
			said = ""
			if logf != nil {
				logf("kubeconfig changed: re-read %s, %d context(s)", m.kubeconfig, len(m.Contexts()))
			}
		}
	}
}
