package provider

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/basilyes/friends_network/internal/apiv1"
)

// handleTunnelControl processes lighthouse-to-provider control messages.
func (s *Service) handleTunnelControl(ctx context.Context, payload []byte) ([]byte, error) {
	var msg apiv1.TunnelControl
	if err := apiv1.DecodeStrictBytes(payload, &msg); err != nil {
		return json.Marshal(apiv1.ProvisionResult{OK: false, Message: "invalid control message: " + err.Error()})
	}
	switch msg.Type {
	case apiv1.TunnelControlObserve:
		if err := s.ingestObservations(ctx, msg.Observed); err != nil {
			return json.Marshal(apiv1.ProvisionResult{OK: false, Message: err.Error()})
		}
		return json.Marshal(apiv1.ProvisionResult{OK: true})
	default:
		return json.Marshal(apiv1.ProvisionResult{OK: false, Message: "unknown control message type"})
	}
}

// ingestObservations updates last-seen and applied revision from lighthouse
// observations. It accepts no health payload.
func (s *Service) ingestObservations(ctx context.Context, observations []apiv1.HostObservation) error {
	for _, obs := range observations {
		host, err := s.store.GetHost(ctx, obs.HostID)
		if err != nil {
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
