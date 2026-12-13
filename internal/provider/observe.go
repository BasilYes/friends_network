package provider

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/basilyes/friends_network/internal/apiv1"
)

// handleTunnelControl processes lighthouse-to-provider control messages for the
// tunnel's network. The network scopes observations to the binding that
// delivered them.
func (s *Service) handleTunnelControl(ctx context.Context, networkID string, payload []byte) ([]byte, error) {
	var msg apiv1.TunnelControl
	if err := apiv1.DecodeStrictBytes(payload, &msg); err != nil {
		return json.Marshal(apiv1.ProvisionResult{OK: false, Message: "invalid control message: " + err.Error()})
	}
	switch msg.Type {
	case apiv1.TunnelControlObserve:
		if err := s.ingestObservations(ctx, networkID, msg.Observed); err != nil {
			return json.Marshal(apiv1.ProvisionResult{OK: false, Message: err.Error()})
		}
		return json.Marshal(apiv1.ProvisionResult{OK: true})
	default:
		return json.Marshal(apiv1.ProvisionResult{OK: false, Message: "unknown control message type"})
	}
}

// ingestObservations updates last-seen and applied revision from lighthouse
// observations. Observations are binding-scoped: a host that belongs to a
// different network is ignored, so one binding can never update another
// network's state. It accepts no health payload.
func (s *Service) ingestObservations(ctx context.Context, networkID string, observations []apiv1.HostObservation) error {
	for _, obs := range observations {
		host, err := s.store.GetHost(ctx, obs.HostID)
		if err != nil {
			continue
		}
		if host.NetworkID != networkID {
			continue
		}
		if host.RevokedAt != nil {
			continue
		}
		dev, err := s.store.GetDeviceByID(ctx, host.DeviceID)
		if err != nil || dev.APIPubKey != obs.DeviceKey {
			continue
		}
		if err := s.store.UpdateHostObservation(ctx, host.ID, obs.Revision, "", obs.SeenAt); err != nil {
			return fmt.Errorf("update host observation: %w", err)
		}
	}
	return nil
}
