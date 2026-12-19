package resources

import "strings"

// imageReference is an image as Docker and containerd read it, written out in
// full, lowered: `nginx:1.27`, `library/nginx:1.27` and
// `docker.io/library/nginx:1.27` are all `docker.io/library/nginx:1.27`.
//
//   - No registry is Docker Hub, `docker.io`; `index.docker.io` is it too. The
//     first component is a registry when it holds a `.` or a `:`, or is
//     `localhost`.
//   - On Docker Hub, a one-component name is under `library/`.
//   - No tag and no digest is the tag `latest`, when tagged is true. A
//     searched reference is not given one, so `library/nginx` still finds
//     every tag of it.
//
// A reference with a scheme (`docker-pullable://`, as a container status may
// write its image) loses it. Anything that is not a reference, by the
// characters it holds, is "".
func imageReference(raw string, tagged bool) string {
	ref := strings.ToLower(strings.TrimSpace(raw))
	if _, rest, found := strings.Cut(ref, "://"); found {
		ref = rest
	}
	if ref == "" || strings.ContainsFunc(ref, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || strings.ContainsRune("._-/:@+", r))
	}) {
		return ""
	}
	name, digest, hasDigest := strings.Cut(ref, "@")
	if hasDigest && (digest == "" || name == "") {
		return ""
	}
	tag := ""
	if colon := strings.LastIndex(name, ":"); colon > strings.LastIndex(name, "/") {
		name, tag = name[:colon], name[colon+1:]
		if tag == "" || name == "" {
			return ""
		}
	}
	if strings.HasPrefix(name, "/") || strings.HasSuffix(name, "/") || strings.Contains(name, "//") {
		return ""
	}
	registry, path := "docker.io", name
	if first, rest, found := strings.Cut(name, "/"); found &&
		(strings.ContainsAny(first, ".:") || first == "localhost") {
		registry, path = first, rest
	}
	if registry == "index.docker.io" {
		registry = "docker.io"
	}
	if registry == "docker.io" && !strings.Contains(path, "/") {
		path = "library/" + path
	}
	out := registry + "/" + path
	switch {
	case tag != "":
		out += ":" + tag
	case tagged && !hasDigest:
		out += ":latest"
	}
	if hasDigest {
		out += "@" + digest
	}
	return out
}
