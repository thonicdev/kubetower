package resources

import (
	"testing"
	"time"

	storagev1 "k8s.io/api/storage/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestTheDefaultStorageClassIsTheNewestThenTheFirstByName(t *testing.T) {
	old := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	class := func(name, key string, made time.Time) storagev1.StorageClass {
		return storagev1.StorageClass{ObjectMeta: metav1.ObjectMeta{Name: name, CreationTimestamp: metav1.NewTime(made), Annotations: map[string]string{key: "true"}}}
	}
	const current, beta = "storageclass.kubernetes.io/is-default-class", "storageclass.beta.kubernetes.io/is-default-class"
	newest := old.Add(time.Hour)
	for want, classes := range map[string][]storagev1.StorageClass{
		"":    {class("a", "example.com/other", newest)},
		"b":   {class("a", current, old), class("b", beta, newest), class("c", "example.com/other", newest.Add(time.Hour))},
		"one": {class("two", current, old), class("one", current, old)},
	} {
		name := ""
		if got := DefaultStorageClass(classes); got != nil {
			name = got.Name
		}
		if name != want {
			t.Errorf("default %q; want %q", name, want)
		}
	}
}
