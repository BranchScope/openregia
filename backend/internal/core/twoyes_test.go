package core

import (
	"context"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"openregia/internal/i18n"
	"openregia/internal/model"
)

// Somebody answers while the same thing is being asked again: the answer stands, and what is asked again is another request.
func TestAskedAgainWhileAnswered(t *testing.T) {
	a, _ := trial(t)
	boss := &model.User{ID: 1, Name: "Boss"}
	eve := &model.User{ID: 2, Name: "Eve"}
	for _, answer := range []string{"yes", "no"} {
		ask := func() *model.TwoAsk {
			return &model.TwoAsk{Kind: "restore", What: i18n.Note("administrator"), Access: "super", Method: "POST", Path: "/api/x/" + answer, Body: "{}", UserID: boss.ID, UserName: boss.Name}
		}
		first := ask()
		if err := a.AskTwo(first); err != nil {
			t.Fatal(err)
		}
		again := ask()
		if err := a.AskTwo(again); err != nil || again.ID != first.ID {
			t.Fatal("asked twice it is not one", err)
		}
		during := false // the answer comes right after the request was found waiting
		const name = "test:answer"
		_ = a.DB.Callback().Query().After("gorm:query").Register(name, func(tx *gorm.DB) {
			if x, ok := tx.Statement.Dest.(*model.TwoAsk); ok && !during && x.ID == first.ID {
				during = true
				y := *x
				if !a.TakeTwo(&y, eve, answer) {
					t.Error("the answer was not taken")
				}
			}
		})
		third := ask()
		err := a.AskTwo(third)
		_ = a.DB.Callback().Query().Remove(name)
		if err != nil || !during {
			t.Fatal(err, during)
		}
		var was model.TwoAsk
		a.DB.First(&was, first.ID)
		if was.Result != answer || was.SecondID != eve.ID || was.DoneAt == nil {
			t.Errorf("%s: the answer is gone: %+v", answer, was)
		}
		if third.ID == first.ID {
			t.Errorf("%s: the same request waits again", answer)
		}
		if a.TakeTwo(&was, eve, "yes") {
			t.Errorf("%s: answered twice", answer)
		}
	}
}

// Asked twice, it is done as it was asked the last time.
func TestAskedAgainKeepsTheLast(t *testing.T) {
	a, _ := trial(t)
	x := model.TwoAsk{Kind: "restore", What: "w", Access: "super", Method: "POST", Path: "/api/x", Body: "first", UserID: 1, UserName: "Boss"}
	y := x
	y.Body = "last"
	if a.AskTwo(&x) != nil || a.AskTwo(&y) != nil {
		t.Fatal("not asked")
	}
	var l []model.TwoAsk
	if a.DB.Find(&l); len(l) != 1 || l[0].Body != "last" || l[0].Result != "" || !l[0].ExpiresAt.Equal(l[0].CreatedAt.Add(twoLasts)) {
		t.Errorf("%+v", l)
	}
}

// What a new key throws away cannot be put back, and leaves nothing that is sealed or that says who somebody is: only who could do what.
func TestForgottenChangesKeepNoSecret(t *testing.T) {
	a, e := trial(t)
	ctx, _ := WithChange(context.Background(), "global:users")
	db := a.With(ctx).DB
	u := model.User{Email: "bob@example.com", Name: "Bob", PasswordHash: "hash", TotpSecret: "ABCDEF"}
	if err := db.Create(&u).Error; err != nil {
		t.Fatal(err)
	}
	db.Create(&model.Playlist{StationID: e.id, Name: "Mine"})
	db.Delete(&u)
	if _, err := a.ChangeKey(); err != nil {
		t.Fatal(err)
	}
	var l []string
	a.DB.Raw("SELECT concat(change, tbl, old, new) FROM openregia_undo ORDER BY id").Scan(&l)
	if len(l) != 2 {
		t.Fatal(l)
	}
	for _, x := range l {
		if x[0] != '-' || !strings.Contains(x, "set_by") || strings.Contains(x, "bob") || strings.Contains(x, "Bob") || strings.Contains(x, "hash") || strings.Contains(x, "totp") {
			t.Error(x)
		}
	}
	a.tendChanges()
	var n int64
	if a.DB.Raw("SELECT count(*) FROM openregia_undo").Scan(&n); n != 2 {
		t.Error("the night took it away", n)
	}
	a.DB.Exec("UPDATE openregia_undo SET change = change + ?", (8 * 24 * time.Hour).Microseconds())
	a.tendChanges()
	if a.DB.Raw("SELECT count(*) FROM openregia_undo").Scan(&n); n != 0 {
		t.Error("it stays after its time", n)
	}
}
