package liq

import (
	"bufio"
	"net"
	"strings"
	"time"

	"openregia/internal/i18n"
)

// Command sends a command to Liquidsoap over the station's socket.
func Command(socket, cmd string) (string, error) {
	if strings.ContainsAny(cmd, "\r\n") {
		cmd = strings.NewReplacer("\r", " ", "\n", " ").Replace(cmd)
	}
	c, err := net.DialTimeout("unix", socket, 2*time.Second)
	if err != nil {
		return "", i18n.Err("The station's audio engine isn't running")
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := c.Write([]byte(cmd + "\n")); err != nil {
		return "", err
	}
	r := bufio.NewReader(c)
	var out []string
	for {
		l, err := r.ReadString('\n')
		l = strings.TrimRight(l, "\r\n")
		if l == "END" {
			_, _ = c.Write([]byte("quit\n"))
			return strings.Join(out, "\n"), nil
		}
		if err != nil {
			return "", err
		}
		out = append(out, l)
	}
}
