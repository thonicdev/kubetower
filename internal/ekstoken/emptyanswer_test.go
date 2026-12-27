package ekstoken

import (
	"context"
	"errors"
	"net/http"
	"testing"
)

// An empty answer of the SSO portal is an error, whichever way the profile
// reaches the portal.
func TestAnEmptyAnswerOfThePortalIsAnError(t *testing.T) {
	const sourced = ssoSessionProfile + `
[profile sourced]
role_arn = arn:aws:iam::111122223333:role/Example
source_profile = prod-devops
region = eu-west-3
`
	for name, spec := range map[string]Spec{
		"a plain profile":  {Profile: "prod-devops"},
		"a role":           {Profile: "prod-devops", RoleARN: "arn:aws:iam::111122223333:role/Example"},
		"a source_profile": {Profile: "sourced"},
	} {
		for _, body := range []string{"", "{}", `{"roleCredentials":null}`} {
			t.Run(name+" "+body, func(t *testing.T) {
				asked := 0
				signedInWith(t, sourced, func(w http.ResponseWriter, _ *http.Request) {
					asked++
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write([]byte(body))
				})
				spec.Cluster, spec.Region = "prod", "eu-west-3"
				p, err := New(context.Background(), spec)
				if err != nil {
					t.Fatal(err)
				}
				_, err = p.Token(context.Background())
				if asked == 0 {
					t.Fatalf("the portal was not asked, so this proves nothing: %v", err)
				}
				if !errors.Is(err, errNoRoleCredentials) {
					t.Errorf("Token answered %v, want errNoRoleCredentials", err)
				}
			})
		}
	}
}
