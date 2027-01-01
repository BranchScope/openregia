package stream

import "time"

// Rest says that the station of an address sleeps: it is there, and whoever comes in has to wake it first. See core/nap.go.
func (m *Mount) Rest() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.resting, m.sounded = true, time.Time{}
	if m.awake {
		m.sleep()
	}
}

// Resting tells whether nothing has arrived since.
func (m *Mount) Resting() bool { m.mu.Lock(); defer m.mu.Unlock(); return m.resting }

// Rise ends the rest of an address, and turns its encoder on again if somebody is already there.
func (m *Mount) Rise() {
	m.mu.Lock()
	m.resting = false
	there := m.lazy != nil && len(m.followers)+len(m.taps)+len(m.clients) > 0
	m.mu.Unlock()
	if there {
		m.wake(0)
	}
}

// Anybody tells whether somebody is listening to a station, also those who are made up to see how many the server can take.
func (h *Hub) Anybody(station uint) bool {
	if c, _ := h.Count(station); c.Total > 0 {
		return true
	}
	for _, m := range h.stationMounts(station) {
		m.mu.Lock()
		n := len(m.clients)
		m.mu.Unlock()
		if n > 0 {
			return true
		}
	}
	return false
}
