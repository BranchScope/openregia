package api

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"openregia/internal/core"
	"openregia/internal/i18n"
	"openregia/internal/model"
)

// userRoutes: who can sign in, and what they can do.
func (s *Server) userRoutes() {
	s.handle("GET", "/api/permissions", "user", "available_permissions", listPermissions)
	s.handle("GET", "/api/users", "global:users", "list_of_users", listUsers)

	s.handle("POST", "/api/users", "global:users", "create_a_user", createUser)
	s.handle("PUT", "/api/users/{id}", "global:users", "edit_a_user", editUser)
	s.handle("DELETE", "/api/users/{id}", "global:users", "delete_a_user", deleteUser)
	s.handle("GET", "/api/roles", "global:users", "list_of_roles", listRoles)

	s.handle("POST", "/api/roles", "global:users", "create_a_role", createRole)
	s.handle("PUT", "/api/roles/{id}", "global:users", "edit_a_role", editRole)
	s.handle("DELETE", "/api/roles/{id}", "global:users", "delete_a_role", deleteRole)
}

func listPermissions(c *Ctx) error {
	return c.JSON(map[string]any{"global": core.GlobalActions, "station": core.StationActions})
}

func listUsers(c *Ctx) error {
	out := []model.User{}
	c.DB.Omit("Panel").Preload("Roles").Order("name, email").Find(&out)
	for i := range out {
		out[i].IsSuperRole = core.IsSuper(&out[i])
		out[i].Roles = out[i].Given // also those that are over, or to come: see access
	}
	return c.JSON(out)
}

func saveUser(c *Ctx, u *model.User) error {
	create := u.ID == 0
	var in struct {
		Name, Email *string
		Password    string
		RoleIDs     *[]uint              `json:"role_ids"`
		Access      *map[uint]model.Stay `json:"access"` // the roles that have a beginning or an end
		Disable2FA  bool                 `json:"disable_2fa"`
	}
	if err := c.Bind(&in); err != nil {
		return err
	}
	if !create && !core.CoversFor(c.User, u.Given, u.Access) {
		return errDenied // whoever manages users cannot take over someone with more permissions, or for longer
	}
	was := *u
	if in.Name != nil {
		u.Name = strings.TrimSpace(*in.Name)
	}
	if in.Email != nil || create {
		e, err := normEmail(ptr(in.Email))
		if err != nil {
			return err
		}
		u.Email = e
		var n int64
		if c.DB.Model(&model.User{}).Where("email = ? AND id <> ?", e, u.ID).Count(&n); n > 0 {
			return bad("a_user_with_this_email_address")
		}
	}
	if in.Password != "" || create {
		if err := core.ValidPassword(in.Password); err != nil {
			return err
		}
		u.PasswordHash = core.HashPassword(in.Password)
	}
	if in.Disable2FA {
		u.TotpSecret, u.RecoveryCodes = "", nil
	}
	roles := u.Given
	if in.RoleIDs != nil {
		roles = nil
		c.DB.Preload("Permissions").Where("id IN ?", append(*in.RoleIDs, 0)).Find(&roles)
	}
	if in.RoleIDs != nil || in.Access != nil {
		times := u.Access
		if in.Access != nil {
			times = *in.Access
		}
		u.Access = map[uint]model.Stay{}
		lasts := false // an administrator without an end
		for _, r := range roles {
			s := times[r.ID]
			if err := checkSpan(was.Access[r.ID], s); err != nil {
				return err
			}
			if s != (model.Stay{}) {
				u.Access[r.ID] = s
			}
			if !core.Covers(c.User, []model.Role{r}) {
				return bad("the_role_role_has_permissions_you", "role", r.Name)
			}
			if !core.CoversFor(c.User, []model.Role{r}, u.Access) {
				return bad("your_own_access_ends_before")
			}
			lasts = lasts || r.IsSuper && s.Until == nil && s.Now(time.Now())
		}
		if !create && core.IsSuper(was.Lasts(nil)) && !lasts && core.LastingAdmins(c.DB) <= 1 {
			return bad("at_least_one_administrator_must_remain")
		}
	}
	if what := adminChange(&was, u, roles, in.Password != ""); what != "" {
		if err := c.two("admins", 0, what); err != nil {
			return err
		}
	}
	if c.User.ID != u.ID && c.again() == nil && (create || in.Password != "" || in.Disable2FA || in.RoleIDs != nil || in.Access != nil || u.Email != was.Email) {
		now := time.Now()
		u.SetBy, u.SetAt = c.User.ID, &now // it is no second person for who did this: see core.MaySecond
	}
	if in.Password != "" && !create {
		defer c.App.ForgetDevices(u.ID, "", "")
	}
	defer c.App.DoorsChanged()
	return c.DB.Transaction(func(tx *gorm.DB) error {
		if create {
			u.CreatedAt, u.Locale, u.Theme = time.Now(), "", "system"
		}
		if err := tx.Omit(clause.Associations).Save(u).Error; err != nil {
			return err
		}
		if in.RoleIDs != nil {
			if err := tx.Model(u).Omit("Roles.*").Association("Roles").Replace(roles); err != nil {
				return err
			}
		}
		if in.Password != "" && !create {
			if err := tx.Where("user_id = ?", u.ID).Delete(&model.Session{}).Error; err != nil {
				return err
			}
		}
		return dropLinks(tx, u.ID)
	})
}

// adminChange tells in words what a change does to an administrator. Empty: it is not about one, or it changes nothing that counts.
func adminChange(was, now *model.User, roles []model.Role, password bool) string {
	super := func(l []model.Role, times map[uint]model.Stay) (is bool, s model.Stay) {
		for _, r := range l {
			if r.IsSuper {
				return true, times[r.ID]
			}
		}
		return false, s
	}
	old, from := super(was.Given, was.Access)
	is, to := super(roles, now.Access)
	if !old && !is {
		return ""
	}
	var l []string
	switch {
	case was.ID == 0:
		l = append(l, i18n.Note("create_the_administrator_name", "name", now.Email))
	case is && !old:
		l = append(l, i18n.Note("make_name_an_administrator", "name", now.Email))
	case old && !is:
		l = append(l, i18n.Note("name_is_no_longer_an_administrator", "name", now.Email))
	}
	if is && (!sameTime(from.Until, to.Until) || !sameTime(from.From, to.From)) {
		l = append(l, i18n.Note("name_is_an_administrator_until", "name", now.Email, "time", untilNote(to.Until)))
	}
	if was.ID > 0 {
		if was.Email != now.Email {
			l = append(l, i18n.Note("the_email_of_name_becomes_other", "name", was.Email, "other", now.Email))
		}
		if password {
			l = append(l, i18n.Note("a_new_password_for_name", "name", was.Email))
		}
		if was.TotpSecret != now.TotpSecret {
			l = append(l, i18n.Note("name_without_two_step_verification", "name", was.Email))
		}
	}
	if len(l) == 0 {
		return ""
	}
	return together(l)
}

func createUser(c *Ctx) error {
	u := &model.User{}
	if err := saveUser(c, u); err != nil {
		return err
	}
	c.Audit("create", "user", u.ID, u.Email, nil)
	return c.JSON(u)
}

func editUser(c *Ctx) error {
	u, err := c.App.UserByID(c.ID("id"))
	if err != nil {
		return err
	}
	if err := saveUser(c, u); err != nil {
		return err
	}
	offAir(c)
	c.Audit("update", "user", u.ID, u.Email, nil)
	return c.JSON(u)
}

func deleteUser(c *Ctx) error {
	u, err := c.App.UserByID(c.ID("id"))
	if err != nil {
		return err
	}
	if u.ID == c.User.ID {
		return bad("you_cant_delete_your_own_account")
	}
	if !core.CoversFor(c.User, u.Given, u.Access) {
		return errDenied
	}
	if slices.ContainsFunc(u.Given, func(r model.Role) bool { return r.IsSuper }) {
		if err := c.two("admins", 0, i18n.Note("delete_the_administrator_name", "name", u.Email)); err != nil {
			return err
		}
	}
	for _, m := range []any{&model.Session{}, &model.ApiKey{}, &model.Passkey{}, &model.LoginToken{}} {
		c.DB.Where("user_id = ?", u.ID).Delete(m)
	}
	if err := c.DB.Select("Roles").Delete(u).Error; err != nil {
		return err
	}
	c.App.ForgetDevices(u.ID, "", "")
	c.DB.Where("user_id = ?", u.ID).Delete(&model.DeviceChoice{})
	c.App.DropPractices("user_id = ?", u.ID)
	offAir(c)
	c.Audit("delete", "user", u.ID, u.Email, nil)
	return c.OK()
}

// offAir ends the live shows from the browser of those who may not make them anymore.
func offAir(c *Ctx) {
	for _, e := range c.App.Engines() {
		l := e.Live()
		var d model.Streamer
		if l == nil || c.DB.First(&d, l.StreamerID).Error != nil {
			continue
		}
		id, ok := strings.CutPrefix(d.Username, "studio-") // see studioDJ
		n, err := strconv.ParseUint(id, 10, 0)
		if !ok || err != nil {
			continue
		}
		u, err := c.App.UserByID(uint(n))
		if err == nil && len(u.Access) > 0 {
			c.App.StillOnAir(u, d.StationID)
		}
		if errors.Is(err, gorm.ErrRecordNotFound) || err == nil && !core.CanStation(u, d.StationID, "studio") {
			e.KickLive(0)
		}
	}
}

func ptr(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func listRoles(c *Ctx) error {
	out := []model.Role{}
	c.DB.Preload("Permissions").Order("id").Find(&out)
	for i := range out {
		c.DB.Table("user_roles").Where("role_id = ?", out[i].ID).Count(&out[i].UserCount)
	}
	return c.JSON(out)
}

func saveRole(c *Ctx, r *model.Role) error {
	if r.IsSuper {
		return bad("the_administrator_role_cant_be_changed")
	}
	var in model.Role
	if err := c.Bind(&in); err != nil {
		return err
	}
	if strings.TrimSpace(in.Name) == "" {
		return bad("give_the_role_a_name")
	}
	user := c.User
	if r.ID > 0 { // what is added lasts as long as who has the role
		if until, held := roleEnd(c.DB, r.ID); held {
			user = c.User.Lasts(until)
		}
	}
	known := func(l [][2]string, in []string) []string { // a name that means nothing is left out
		return slices.DeleteFunc(in, func(a string) bool { return !slices.ContainsFunc(l, func(k [2]string) bool { return k[0] == a }) })
	}
	in.Global = known(core.GlobalActions, in.Global)
	for i := range in.Permissions {
		in.Permissions[i].Actions = known(core.StationActions, in.Permissions[i].Actions)
	}
	for _, g := range in.Global { // nobody can grant more than they have
		if !core.CanGlobal(user, g) {
			return bad("you_cant_grant_a_permission_you")
		}
	}
	for _, p := range in.Permissions {
		for _, a := range p.Actions {
			if !core.CanStation(user, p.StationID, a) {
				return bad("you_cant_grant_a_permission_you")
			}
		}
	}
	r.Name, r.Global = strings.TrimSpace(in.Name), in.Global
	return c.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Omit(clause.Associations).Save(r).Error; err != nil {
			return err
		}
		tx.Where("role_id = ?", r.ID).Delete(&model.RolePermission{})
		r.Permissions = nil
		for _, p := range in.Permissions {
			if len(p.Actions) == 0 {
				continue
			}
			p.ID, p.RoleID = 0, r.ID
			if err := tx.Create(&p).Error; err != nil {
				return err
			}
			r.Permissions = append(r.Permissions, p)
		}
		return nil
	})
}

// roleEnd is when the last of who has a role stops having it. Nil: never.
func roleEnd(db *gorm.DB, role uint) (until *time.Time, held bool) {
	var us []model.User
	db.Select("id", "access").Where("id IN (SELECT user_id FROM user_roles WHERE role_id = ?)", role).Find(&us)
	for _, u := range us {
		end := u.Access[role].Until
		if end == nil {
			return nil, true
		}
		if until == nil || end.After(*until) {
			until = end
		}
	}
	return until, len(us) > 0
}

func createRole(c *Ctx) error {
	r := &model.Role{}
	if err := saveRole(c, r); err != nil {
		return err
	}
	c.Audit("create", "role", r.ID, r.Name, nil)
	return c.JSON(r)
}

func editRole(c *Ctx) error {
	var r model.Role
	if err := c.DB.Preload("Permissions").First(&r, c.ID("id")).Error; err != nil {
		return err
	}
	if !core.Covers(c.User, []model.Role{r}) {
		return errDenied
	}
	if err := saveRole(c, &r); err != nil {
		return err
	}
	offAir(c)
	c.Audit("update", "role", r.ID, r.Name, nil)
	return c.JSON(r)
}

func deleteRole(c *Ctx) error {
	var r model.Role
	if err := c.DB.Preload("Permissions").First(&r, c.ID("id")).Error; err != nil {
		return err
	}
	if !core.Covers(c.User, []model.Role{r}) {
		return errDenied
	}
	if r.IsSuper {
		return bad("the_administrator_role_cant_be_deleted")
	}
	c.DB.Exec("DELETE FROM user_roles WHERE role_id = ?", r.ID)
	if err := c.DB.Delete(&r).Error; err != nil {
		return err
	}
	offAir(c)
	c.Audit("delete", "role", r.ID, r.Name, nil)
	return c.OK()
}
