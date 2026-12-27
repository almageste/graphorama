package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/almageste/graphorama/internal/app"
)

func TestAdminBackup(t *testing.T) {
	f := newAdminFixture(t)
	b := f.browser(t, "alpha.test")
	csrf := b.signIn()
	post := func() (int, string) {
		rec := b.do("POST", "/admin/backup", url.Values{"csrf": {csrf}})
		return rec.Code, rec.Header().Get("Location")
	}
	page := func(path string, want ...string) {
		t.Helper()
		body := b.do("GET", path, nil).Body.String()
		for _, w := range want {
			if !strings.Contains(body, w) {
				t.Errorf("%s: missing %q", path, w)
			}
		}
	}

	// Without any copy set up: no section, and nothing to start.
	if body := b.do("GET", "/admin/settings", nil).Body.String(); strings.Contains(body, "Copie hors du serveur") {
		t.Error("section shown without any copy set up")
	}
	if code, _ := post(); code != http.StatusNotFound {
		t.Errorf("start without any copy set up: %d", code)
	}

	f.backups.Set(app.BackupDone)
	page("/admin/settings", "Copie hors du serveur", "Dernière copie réussie : 19 décembre 2026, 19 h 00.")
	if code, to := post(); code != http.StatusSeeOther || to != "/admin/settings?ok=backup-recent#backup" || f.backups.Requests != 0 {
		t.Errorf("right after a copy: %d %s", code, to)
	}
	page("/admin/settings?ok=backup-recent", "date de moins de 10 minutes")

	f.clock.Advance(app.BackupMinInterval)
	if rec := b.do("POST", "/admin/backup", url.Values{"csrf": {"fake"}}); rec.Code != http.StatusForbidden || f.backups.Requests != 0 {
		t.Errorf("CSRF: %d", rec.Code)
	}
	if code, to := post(); code != http.StatusSeeOther || to != "/admin/settings#backup" || f.backups.Requests != 1 {
		t.Errorf("start: %d %s", code, to)
	}
	page("/admin/settings", "Copie demandée le 19 décembre 2026, 19 h 10", `type="submit" disabled>Lancer une copie maintenant`)
	f.backups.Set(app.BackupRunning)
	page("/admin/settings", "Copie en cours depuis")
	f.backups.Set(app.BackupFailed)
	page("/admin/settings", "La dernière copie a échoué", "Dernière copie réussie : 19 décembre 2026, 19 h 00.", `type="submit">Lancer une copie maintenant`)
}
