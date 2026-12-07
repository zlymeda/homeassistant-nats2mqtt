package executor

import (
	"encoding/json"

	"github.com/nats-io/nats.go"
)

// RegisterBridgeMapping asks the NATS-MQTT bridge to forward <prefix>/# both ways; without it HA receives
// discovery but no states, and its commands land on mqtt.<prefix>.> instead of <prefix>.>. The bridge
// persists mappings and skips duplicates, so registering on every start is fine.
func RegisterBridgeMapping(nc *nats.Conn, prefix string) error {
	payload, err := json.Marshal(map[string]string{
		"mqtt_filter":  prefix + "/#",
		"nats_subject": prefix + ".>",
	})
	if err != nil {
		return err
	}
	return nc.Publish("mqtt.$BRIDGE.register", payload)
}
