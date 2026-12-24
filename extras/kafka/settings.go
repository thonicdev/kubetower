package kafka

import (
	"net/http"
	"os"
	"strings"

	"github.com/thonicdev/kubetower/extension"
)

const (
	// SettingMessages opens the messages of a topic. It is a line of text and
	// not a checkbox because the server must read it: a checkbox is read by
	// the browser alone.
	SettingMessages = "messages"
	// MessagesEnv decides it on every cluster, and is the only way in where
	// the page may not write a text setting (the server profile).
	MessagesEnv = "KT_KAFKA_MESSAGES"

	messagesOff = "off"
	messagesOn  = "on"
)

// Settings is what Settings, Extra draws for the Kafka Explorer.
func (Kafka) Settings() []extension.Setting {
	return []extension.Setting{{
		Key:         SettingMessages,
		PerCluster:  true,
		Label:       "Messages",
		Text:        true,
		Placeholder: messagesOff,
		Choices:     []extension.Choice{{Value: messagesOff, Label: "Off"}, {Value: messagesOn, Label: "On"}},
		Env:         MessagesEnv,
	}}
}

var _ extension.Configurable = Kafka{}

// messagesOpen says whether the messages of a cluster may be read. Anything
// but "on" is off, a value nobody foresaw included; the variable decides alone
// where it is set.
func messagesOpen(r *http.Request, h extension.Host, cluster string) bool {
	if v := strings.TrimSpace(os.Getenv(MessagesEnv)); v != "" {
		return v == messagesOn
	}
	return h.Setting(r, cluster, SettingMessages) == messagesOn
}
