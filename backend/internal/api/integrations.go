package api

import (
	"cmp"
	"strings"

	"openregia/internal/core"
	"openregia/internal/model"
	"openregia/internal/vault"
)

// hidden is what the browser sees in place of a secret, and sends back when it does not change.
const hidden = "••••••••"

func (s *Server) integrationRoutes() {
	s.handle("GET", "/api/webhook-types", "user", "types_of_integration", webhookTypes)
	register(s, webhooks)
	s.handle("POST", station+"/webhooks/{id}/test", "station:webhooks", "test_the_integration", testWebhook)
}

func webhookTypes(c *Ctx) error {
	return c.JSON(map[string]any{"types": core.WebhookTypes, "triggers": core.Triggers})
}

var webhooks = resource[model.Webhook]{
	path: "webhooks", perm: "webhooks", class: "integration", name: func(w *model.Webhook) string { return w.Name },
	defaults: func(_ *Ctx, w *model.Webhook) { w.IsEnabled = true },
	check: func(c *Ctx, old, w *model.Webhook) error {
		ok := false
		for _, t := range core.WebhookTypes {
			if t.Type != w.Type {
				continue
			}
			ok = true
			moved := old != nil && old.Type != w.Type
			for _, f := range t.Fields {
				moved = moved || f.Type == "url" && old != nil && !sameHost(old.Config[f.Key], w.Config[f.Key])
			}
			for _, f := range t.Fields {
				if f.Type == "password" && w.Config[f.Key] == hidden {
					if w.Config[f.Key] = ""; old != nil && old.Config[f.Key] != "" {
						if moved { // it would go to whoever is at the new address
							return bad("type_the_secret_again")
						}
						w.Config[f.Key] = old.Config[f.Key]
					}
				}
				if f.Required && strings.TrimSpace(w.Config[f.Key]) == "" {
					return bad("fill_in_the_field_name", "name", f.Label)
				}
				if f.Type == "url" && w.Config[f.Key] != "" {
					if err := validURL(w.Config[f.Key]); err != nil {
						return err
					}
					if err := c.App.CheckAddress(w.Config[f.Key]); err != nil {
						return err
					}
				}
			}
			w.Name = cmp.Or(strings.TrimSpace(w.Name), t.Name)
		}
		if !ok {
			return bad("unknown_type_of_integration")
		}
		w.LastError = ""
		return nil
	},
	show: func(_ *Ctx, l []*model.Webhook) { // secret keys never go back to the browser
		for _, w := range l {
			cfg := map[string]string{}
			if vault.LockedMap(w.Config) { // to be typed again, or opened with the key it was sealed with
				w.Config = cfg
				continue
			}
			for k, v := range w.Config {
				cfg[k] = v
			}
			for _, t := range core.WebhookTypes {
				if t.Type == w.Type {
					for _, f := range t.Fields {
						if f.Type == "password" && cfg[f.Key] != "" {
							cfg[f.Key] = hidden
						}
					}
				}
			}
			w.Config = cfg
		}
	},
	hide: func(w *model.Webhook) { w.Config = map[string]string{} }, // the address of a Discord channel is as good as its password
}

func testWebhook(c *Ctx) error {
	w, err := own[model.Webhook](c)
	if err != nil {
		return err
	}
	if err := c.App.TestWebhook(w); err != nil {
		return bad("sending_failed_error", "error", core.Explain(err))
	}
	return c.OK()
}
