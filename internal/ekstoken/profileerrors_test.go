package ekstoken

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// The errors of a profile's credential_process are one short sentence each,
// whichever way the profile reaches it.
func TestTheErrorsOfAProfileAreShort(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fixture is a shell command")
	}
	const role = "arn:aws:iam::111122223333:role/deploy"
	for name, c := range map[string]struct {
		output, after string
		want          error
	}{
		"not JSON":        {"Loading", "", errProcess},
		"cut JSON":        {`{"Version":1,"AccessKeyId":"` + fakeKeyID + `"`, "", errProcess},
		"two lines":       {"Loading\n{}", "", errProcess},
		"nothing":         {"", "", errProcess},
		"another version": {`{"Version":2}`, "", errProcess},
		"it fails":        {"Loading", "; exit 3", errProcessFailed},
	} {
		for _, spec := range []Spec{{Profile: "direct"}, {Profile: "direct", RoleARN: role}, {Profile: "sourced"}} {
			t.Run(name+" "+spec.Profile+" "+spec.RoleARN, func(t *testing.T) {
				printed := filepath.Join(t.TempDir(), "printed")
				if err := os.WriteFile(printed, []byte(c.output), 0o600); err != nil {
					t.Fatal(err)
				}
				awsFiles(t, "[profile direct]\nregion = eu-west-3\ncredential_process = cat "+printed+c.after+
					"\n\n[profile sourced]\nregion = eu-west-3\nrole_arn = "+role+"\nsource_profile = direct\n", "")
				spec.Cluster, spec.Region = "prod", "eu-west-3"
				p, err := New(context.Background(), spec)
				if err != nil {
					t.Fatal(err)
				}
				_, signing := p.Token(context.Background())
				_, asking := p.Identity(context.Background())
				for start, err := range map[string]error{
					`signing a token for "prod": `:      signing,
					`asking STS who signs for "prod": `: asking,
				} {
					if err == nil || err.Error() != start+c.want.Error() {
						t.Errorf("got %v, want %s%v", err, start, c.want)
					}
				}
			})
		}
	}
}
