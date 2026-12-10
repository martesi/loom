//go:build !windows && !linux

package service

func openInspectorMove(_ string, _ inspectorMoveStep) (*InspectorMove, error) {
	return nil, ErrInspectorMoveUnsupported
}

func (m *InspectorMove) rename(_ bool) error { return ErrInspectorMoveUnsupported }
