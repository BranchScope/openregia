package core

import (
	"time"

	"openregia/internal/i18n"
	"openregia/internal/model"
)

// MoveRundown goes to an item of a show, and writes down how long the one before really lasted. Without an item the show is over.
func (a *App) MoveRundown(m *model.Rundown, to *int) error {
	now := time.Now()
	if to != nil && (*to < 0 || *to >= len(m.Items)) {
		return i18n.Err("there_is_nothing_at_this_place")
	}
	if m.StartedAt != nil && m.Since != nil && m.Index < len(m.Items) && (to == nil || *to != m.Index) {
		m.Items[m.Index].Took = now.Sub(*m.Since).Seconds()
	}
	switch {
	case to == nil:
		m.StartedAt, m.Since, m.Index = nil, nil, 0
	case m.StartedAt == nil:
		for i := range m.Items {
			m.Items[i].Took = 0
		}
		m.StartedAt, m.Since, m.Index = &now, &now, *to
	case *to != m.Index:
		m.Since, m.Index = &now, *to
	}
	if err := a.DB.Model(m).Select("Items", "StartedAt", "Since", "Index").Updates(m).Error; err != nil {
		return err
	}
	a.Bus.Publish(m.StationID, "rundown", m, false)
	return nil
}
