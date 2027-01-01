package api

import (
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"logscope/internal/model"
)

func TestMaskPatterns(t *testing.T) {
	m, err := (masking{Credentials: true, Email: true, Fields: []string{"customer.id", "private_id"}}).compile()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range [][2]string{
		{`{"level":"error", "password": "two \"words\"", "Token":"value","pwd": "abc\\", "after": 1}`,
			`{"level":"error", "password": "***", "Token":"***","pwd": "***", "after": 1}`},
		{"Örnek şifre='a b' parola: x user=test+sample@example.org", "Örnek şifre='***' parola: *** user=***"},
		{"X-Api-Key: fake-key\nAuthorization: Bearer test-123.a_b\nBasic YWJjZA==", "X-Api-Key: ***\nAuthorization: ***\nBasic ***"},
		{"GET /?access_token=xyz&refreshToken=abc&mode=full", "GET /?access_token=***&refreshToken=***&mode=full"},
		{"customer.id=145 CustomerXid=ok PRIVATE_ID: 76", "customer.id=*** CustomerXid=ok PRIVATE_ID: ***"},
		{"mysql://user:fake@host:45/db", "mysql://***@host:45/db"},
		{"INFO secret_service=ok notpassword=abc login failed", "INFO secret_service=ok notpassword=abc login failed"},
		{`ERROR password="no end quote here`, `ERROR password="***"`},
		{`WARN --password='partial\`, `WARN --password='***'`},
		{"Authorization: Token abc-def\napi_token=hello", "Authorization: ***\napi_token=***"},
		{`{"token":"value","client_secret":"other","session":"ok"}`, `{"token":"***","client_secret":"***","session":"ok"}`},
	} {
		if got := m.apply(tc[0]); got != tc[1] {
			t.Errorf("got %q, want %q", got, tc[1])
		}
		if got := (masker{}).apply(tc[0]); got != tc[0] {
			t.Errorf("disabled: %q", got)
		}
	}
}

func TestProtectionMaskBeforePersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.db")
	f := start(t, path)
	base := now() - minute
	token := watchForTest(t, f, base)
	var info archiveInfo
	f.call("GET", "protection", nil, "", 200, &info)
	if !info.Masking.Credentials || info.Masking.Email || info.Masking.Fields == nil || info.Retention.Automatic || info.Retention.Days != 30 || info.Total != 0 {
		t.Fatal(info)
	}
	draft := masking{Version: 1, Credentials: true, Email: true, Fields: []string{"client_id"}}
	var preview struct {
		Message string
		Changed bool
	}
	f.call("POST", "protection/mask-preview", object{"masking": draft, "message": "client_id=123 password=sample"}, "", 200, &preview)
	if preview.Message != "client_id=*** password=***" || !preview.Changed || f.n("select count(*) from logs") != 0 || f.n("select mask_email from archive_settings") != 0 {
		t.Fatal(preview)
	}
	f.call("PUT", "protection/masking", draft, "", 200, nil)
	f.call("PUT", "protection/masking", draft, "", 409, nil)
	f.call("PATCH", "sources/1", object{"rules": checkoutRules()}, "", 200, nil)
	b := model.Batch{SourceID: 1, From: base, To: base + 100, Partial: true, Events: []model.Event{
		{UID: "1", At: base, Message: "ERROR token=fake1 user=alex@example.org"},
		{UID: "2", At: base + 1, Message: "ERROR token=fake2 user=kim@example.org"},
		{UID: "3", At: base + 2, Message: "ERROR client_id=probe"},
		{UID: "4", At: base + 3, Message: `{"password":"fake3","DB_PASS":"fake4","SECRET_KEY":"fake5","cmd":"mysqldump -P3306 -pfake6 db","level":"fatal"}`},
	}}
	f.call("POST", "agent/batch", b, token, 200, nil)
	b.Partial = false
	f.call("POST", "agent/batch", b, token, 200, nil)
	if f.n("SELECT count(*) FROM logs") != 4 || f.n("SELECT count(*) FROM alarms") != 2 || f.n("SELECT count(*) FROM log_exclusions WHERE reason='excluded'") != 1 ||
		f.n("SELECT occurrences FROM alarms WHERE message='ERROR token=*** user=***'") != 2 || f.n("SELECT count(*) FROM alarms WHERE severity='critical'") != 1 {
		t.Fatal("lost original rule decisions or counted twice")
	}
	for _, relation := range []string{"logs", "alarms"} {
		if f.n("SELECT count(*) FROM "+relation+" WHERE message LIKE '%fake%' OR message LIKE '%example.org%' OR message LIKE '%probe%'") != 0 {
			t.Fatal("unmasked text stored in " + relation)
		}
	}
	var logs struct{ Rows []logRow }
	f.call("GET", "logs?q=fake1", nil, "", 200, &logs)
	if len(logs.Rows) > 0 {
		t.Fatal("raw text searchable")
	}
	f.h.Close()
	f.s.Close()
	f = start(t, path)
	f.login()
	f.call("GET", "protection", nil, "", 200, &info)
	if !info.Masking.Email || info.Masking.Version != 2 || info.Masking.Fields[0] != "client_id" {
		t.Fatal(info)
	}
	rows := nextFrame(t, f.openStream("", ""), 4, 4, true, false)
	for _, row := range rows {
		if !strings.Contains(row.Message, "***") {
			t.Fatal("unmasked stream")
		}
	}
}

func TestMaskInputAndMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.db")
	f := start(t, path)
	f.login()
	f.register("existing")
	if _, err := f.s.db.Exec("DROP TABLE archive_settings"); err != nil {
		t.Fatal(err)
	}
	f.h.Close()
	f.s.Close()
	f = start(t, path)
	f.login()
	for _, fields := range [][]string{nil, {"bad*"}, {"a", "A"}, {""}, {strings.Repeat("x", 49)}, make([]string, 17)} {
		f.call("PUT", "protection/masking", masking{Version: 1, Fields: fields}, "", 400, nil)
	}
	f.call("PUT", "protection/masking", object{"version": 1, "credentials": true, "fields": []string{}}, "", 400, nil)
	for _, text := range []string{" ", strings.Repeat("a", 16385)} {
		f.call("POST", "protection/mask-preview", object{"message": text}, "", 400, nil)
	}
	if f.n("SELECT mask_credentials FROM archive_settings") != 0 || f.n("SELECT mask_version FROM archive_settings") != 1 {
		t.Fatal("changed previous policy")
	}
}

func TestCredentialNamesAndDatabaseTools(t *testing.T) {
	m := masker{credentials: true}
	for input, want := range map[string]string{
		"DB_PASS=hidden smtp_pass: hidden passphrase=hidden":           "DB_PASS=*** smtp_pass: *** passphrase=***",
		"SECRET_KEY=hidden ENCRYPTION_KEY=hidden signing-key=hidden":   "SECRET_KEY=*** ENCRYPTION_KEY=*** signing-key=***",
		"DB_ŞİFRE=hidden kullanıcı_şifre=hidden müşteri_parola=hidden": "DB_ŞİFRE=*** kullanıcı_şifre=*** müşteri_parola=***",
		`{"secret_key":"hidden"}`:                                      `{"secret_key":"***"}`,
		"pass: 10 bypass=123 mysql -P3306":                             "pass: 10 bypass=123 mysql -P3306",
		"mysqldump -phidden db; mysqladmin -p'hidden value' status":    "mysqldump -p*** db; mysqladmin -p*** status",
		"mysql -P3306 -phidden db":                                     "mysql -P3306 -p*** db",
		"mariadb-dump -p hidden db":                                    "mariadb-dump -p *** db",
	} {
		if got := m.apply(input); got != want {
			t.Errorf("%q got %q expected %q", input, got, want)
		}
	}
}

func TestMySQLPasswordTypedAfterSpace(t *testing.T) {
	m := masker{credentials: true}
	for input, want := range map[string]string{
		"mysql -u root -p 123456; mysql -p 'hidden value' db":                  "mysql -u root -p ***; mysql -p *** db",
		"mysql -p 123:example db":                                              "mysql -p *** db",
		"mysqldump -p 123456: access denied":                                   "mysqldump -p *** access denied",
		"mysql -p 123:456 db":                                                  "mysql -p *** db",
		"mysql -p 3306:3306 db":                                                "mysql -p *** db",
		"mysql -p 'a;b|c' db; mariadb -p 777:secret":                           "mysql -p *** db; mariadb -p ***",
		"mysql -p 123:secret db; docker run --name mysql -p 3306:3306 mysql:8": "mysql -p *** db; docker run --name mysql -p 3306:3306 mysql:8",
		"docker run --name mysql -p 3306:3306 mysql:8; mysql -p 123:456 db":    "docker run --name mysql -p 3306:3306 mysql:8; mysql -p *** db",
		"docker run --rm mysql:8 mysql -p 123:456 db":                          "docker run --rm mysql:8 mysql -p *** db",
		"docker run --name mysql mysql:8 mysql -p 123:456 db":                  "docker run --name mysql mysql:8 mysql -p *** db",
		"docker exec db mysql -p 123:456 db":                                   "docker exec db mysql -p *** db",
		"mysql -u root -p 2027-hidden db":                                      "mysql -u root -p *** db",
		"mysqldump --where='a && b' -p hidden db":                              "mysqldump --where='a && b' -p *** db",
		"docker run --name mysql -p 3306:3306 mysqld -p hidden":                "docker run --name mysql -p 3306:3306 mysqld -p ***",
		"docker run --name mysql -p 3306:3306 x -phidden":                      "docker run --name mysql -p 3306:3306 x -p***",
		"docker exec db mysql -p hidden && mkdir -p /run/mysqld":               "docker exec db mysql -p *** && mkdir -p /run/mysqld",
	} {
		if got := m.apply(input); got != want {
			t.Errorf("%q got %q expected %q", input, got, want)
		}
	}
	// Other commands and options on a MySQL line stay readable.
	for _, input := range []string{
		"apt-get install -y mysql-server && mkdir -p /run/mysqld",
		"sudo -u mysql mkdir -p /run/mysqld",
		"docker run -d --name mysql -p 3306:3306 mysql:8",
		"podman run --name=mariadb -p 13306:3306 -p 8080:80/tcp mariadb",
		"docker run --name mysql -p 127.0.0.1:3306:3306/tcp mysql:8",
		`{"cmd":"docker run --name mysql -p 3306:3306"}`,
		"mysql -u root -p -h db01 shop",
		"mysql -u root -p < dump.sql",
		"mysqldump -u root -p > dump.sql && echo ok",
		"mysql -u root -p",
	} {
		if got := m.apply(input); got != input {
			t.Errorf("%q changed to %q", input, got)
		}
	}
}

func TestMySQLColonValuesMaskedBeforePersistence(t *testing.T) {
	f := start(t, ":memory:")
	at := now() - minute
	key := watchForTest(t, f, at)
	batch := model.Batch{SourceID: 1, From: at, To: at + 10, Events: []model.Event{
		{At: at, UID: "1", Message: "ERROR mysqldump -p 123:example db"},
		{At: at + 1, UID: "2", Message: "ERROR mysql -p 123456: access denied"},
	}}
	f.call("POST", "agent/batch", batch, key, 200, nil)
	for _, relation := range []string{"logs", "alarms"} {
		if f.n("SELECT count(*) FROM "+relation) != 2 {
			t.Fatal("expected two events in " + relation)
		}
		if n := f.n("SELECT count(*) FROM " + relation + " WHERE message LIKE '%123:example%' OR message LIKE '%123456%'"); n != 0 {
			t.Errorf("unmasked values in %s (%d rows)", relation, n)
		}
	}
}

func TestApplicationAndCommandCredentials(t *testing.T) {
	m := masker{credentials: true}
	for _, tc := range [][2]string{
		{"SECRET_KEY_BASE=fixture APP_KEY=base64:fixture==", "SECRET_KEY_BASE=*** APP_KEY=***"},
		{`{"secret_key_base":"fixture","app-key":"fixture","app_key_id":"ok"}`, `{"secret_key_base":"***","app-key":"***","app_key_id":"ok"}`},
		{"rails.secret_key_base='fixture x' normal_key=ok", "rails.secret_key_base='***' normal_key=ok"},
		{"redis-cli -a 'fixture x\nnext", "redis-cli -a ***\nnext"},
		{"redis-cli -h cache -a fixture PING", "redis-cli -h cache -a *** PING"},
		{"redis-cli -afixture; redis-cli --pass='fixture x' get key", "redis-cli -a***; redis-cli --pass=*** get key"},
		{`sshpass -p'fixture ; x' ssh -p 2222 node`, "sshpass -p*** ssh -p 2222 node"},
		{`sshpass -p "fixture \" x" ssh node`, "sshpass -p *** ssh node"},
		{"curl -sS -u user:fixture https://example.org", "curl -sS -u *** https://example.org"},
		{`curl -u'user:fixture value' -uother:fixture https://example.org`, "curl -u*** -u*** https://example.org"},
		{`curl --user user:"fixture value" https://example.org`, "curl --user *** https://example.org"},
		{`curl --user=user:fixture\ value https://example.org`, "curl --user=*** https://example.org"},
		{`{"cmd":"curl -u user:fixture","ms":17}`, `{"cmd":"curl -u ***","ms":17}`},
		{`cmd="curl -u user:fixture" Failed to connect to 192.168.1.5`, `cmd="curl -u ***" Failed to connect to 192.168.1.5`},
		{`cmd='redis-cli -a fixture' connection failed`, `cmd='redis-cli -a ***' connection failed`},
		{`cmd='/usr/bin/redis-cli -afixture' connection failed`, `cmd='/usr/bin/redis-cli -a***' connection failed`},
		{`cmd="curl -u user:\" fixture value\"" connection failed`, `cmd="curl -u ***" connection failed`},
		{`{"cmd":"curl -u user:fixture" , "status":"Failed to connect"}`, `{"cmd":"curl -u ***" , "status":"Failed to connect"}`},
		{`cmd="curl -u user:' fixture value'" connection failed`, `cmd="curl -u ***" connection failed`},
		{`cmd='curl -u user:" fixture value"' connection failed`, `cmd='curl -u ***' connection failed`},
		{`curl -u user:" fixture value`, `curl -u ***`},
		{`{"cmd":"curl -u user:\" fixture value`, `{"cmd":"curl -u ***`},
		{`{"cmd":"curl -u \"user:fixture value\" https://example.org"}`, `{"cmd":"curl -u *** https://example.org"}`},
		{`curl -sSu user:fixture https://example.org`, `curl -sSu *** https://example.org`},
		{`redis-cli --pass fixture ping && sshpass -pfixture ssh -p 2222 host`, `redis-cli --pass *** ping && sshpass -p*** ssh -p 2222 host`},
		{`{"hook":"https:\/\/hooks.slack.com\/services\/TXX\/BYY\/fixture"}`, `{"hook":"https:\/\/hooks.slack.com\/services\/***"}`},
		{`{"cmd":"curl -u user:fixture"}`, `{"cmd":"curl -u ***"}`},
		{`curl -H "x: a && b" -u 'user:fixture x' | sort -u data`, `curl -H "x: a && b" -u *** | sort -u data`},
		{`/usr/bin/redis-cli -a "fixture x`, "/usr/bin/redis-cli -a ***"},
		{`https://hooks.slack.com/services/TXX/BYY/fixture?value=fixture`, `https://hooks.slack.com/services/***`},
		{`{"url":"https://hooks.slack-gov.com/services/TXX/BYY/fixture"}`, `{"url":"https://hooks.slack-gov.com/services/***"}`},
		{`https://hooks.slack.com/triggers/TXX/BYY/fixture`, `https://hooks.slack.com/triggers/***`},
	} {
		if got := m.apply(tc[0]); got != tc[1] {
			t.Errorf("%q got %q want %q", tc[0], got, tc[1])
		}
		if got := (masker{}).apply(tc[0]); got != tc[0] {
			t.Errorf("unexpected mask when disabled: %q", got)
		}
	}
	for _, input := range []string{
		"app_key_id=ok secret_key_base_version=1 normal_app_key_name=plain",
		"mycurl -u normal redis-cli-helper -a 10 ssh -p 2222",
		"curl -A agent --upload-file archive.zip",
		"curl --url https://example.org && sort -u data",
		"redis-cli PING; ls -a data",
		"sshpass -e ssh -p 2222 node",
		"https://hooks.slack.com/help https://hooks.slack.com.example.org/services/a/b/c",
	} {
		if got := m.apply(input); got != input {
			t.Errorf("unexpected mask: %q became %q", input, got)
		}
	}
}

func TestApplicationCommandAndWebhookPersistence(t *testing.T) {
	f := start(t, ":memory:")
	at := now() - minute
	key := watchForTest(t, f, at)
	batch := model.Batch{SourceID: 1, From: at, To: at + 10}
	for i, msg := range []string{
		"ERROR SECRET_KEY_BASE=fixture1 APP_KEY=fixture2",
		"ERROR redis-cli -a fixture3 get key",
		"ERROR sshpass -p'fixture4 additional' ssh node",
		"ERROR curl -u user:fixture5 https://example.org",
		"ERROR hook https://hooks.slack.com/services/TXX/BYY/fixture6",
	} {
		batch.Events = append(batch.Events, model.Event{At: at + int64(i), UID: strconv.Itoa(i), Message: msg})
	}
	f.call("POST", "agent/batch", batch, key, 200, nil)
	for _, relation := range []string{"logs", "alarms"} {
		if f.n("SELECT count(*) FROM "+relation) != len(batch.Events) {
			t.Fatal("missing records in " + relation)
		}
		if n := f.n("SELECT count(*) FROM " + relation + " WHERE message LIKE '%fixture%' OR message LIKE '%additional%' OR message NOT LIKE '%***%'"); n != 0 {
			t.Errorf("unmasked values in %s (%d rows)", relation, n)
		}
	}
}
