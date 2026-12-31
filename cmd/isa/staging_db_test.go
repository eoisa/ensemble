package main

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/eoisa/isa-harness/internal/core"
	"github.com/eoisa/isa-harness/internal/staging"
	"github.com/jackc/pgx/v5"
)

type stageDatabase struct {
	admin, runtime, certificate string
	port                        int
	conn                        *pgx.Conn
}

func stageFile(t *testing.T, path string, contents []byte) {
	t.Helper()
	if err := os.WriteFile(path, contents, 0600); err != nil {
		t.Fatal(err)
	}
}

// The only TCP listener accepts encrypted loopback connections for the dedicated
// test logins. Administration uses a separate owner-only local Unix socket.
func newStageDatabase(t *testing.T, p *staging.Plan) *stageDatabase {
	t.Helper()
	home, err := os.MkdirTemp("/tmp", "isa-stage-")
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(home, "pg")
	proc := func(name string, args ...string) error {
		ctx, stop := context.WithTimeout(context.Background(), 45*time.Second)
		defer stop()
		cmd := exec.CommandContext(ctx, name, args...)
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + home, "LC_ALL=C"}
		return cmd.Run()
	}
	t.Cleanup(func() {
		if _, err := os.Stat(filepath.Join(dir, "postmaster.pid")); err == nil {
			if proc("pg_ctl", "-D", dir, "-m", "fast", "-w", "stop") != nil {
				t.Error("could not stop temporary PostgreSQL", dir)
				return
			}
		}
		if err := os.RemoveAll(home); err != nil {
			t.Error(err)
		}
	})
	if proc("initdb", "-D", dir, "-U", "isa_setup", "--auth-local=trust", "--auth-host=reject", "--encoding=UTF8", "--locale=C") != nil {
		t.Fatal("could not initialize temporary PostgreSQL")
	}
	secret, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	cert := x509.Certificate{
		Subject: pkix.Name{CommonName: "isa-stage"}, SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour),
		KeyUsage:    x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)},
	}
	der, err := x509.CreateCertificate(rand.Reader, &cert, &cert, &secret.PublicKey, secret)
	if err != nil {
		t.Fatal(err)
	}
	pub := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	stageFile(t, filepath.Join(dir, "server.key"), pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(secret)}))
	stageFile(t, filepath.Join(dir, "server.crt"), pub)
	file := filepath.Join(home, "trust.pem")
	stageFile(t, file, pub)
	dummy, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := dummy.Addr().(*net.TCPAddr).Port
	p.Database.Port = port
	p.Database.Host = "127.0.0.1"
	if !core.ValidPoolLogin(p.API.Login) || !core.ValidPoolLogin(p.Workers.Login) {
		t.Fatal("unsafe login in test plan")
	}
	logins := p.API.Login + "," + p.Workers.Login
	if p.Publisher != nil {
		if !core.ValidPoolLogin(p.Publisher.Login) {
			t.Fatal("unsafe publication login")
		}
		logins += "," + p.Publisher.Login
	}
	stageFile(t, filepath.Join(dir, "pg_hba.conf"), fmt.Appendf(nil,
		"local all all trust\nhostssl isa %s 127.0.0.1/32 scram-sha-256\n", logins))
	stageFile(t, filepath.Join(dir, "postgresql.auto.conf"), fmt.Appendf(nil,
		"listen_addresses='127.0.0.1'\nport=%d\nunix_socket_directories='%s'\nssl=on\npassword_encryption='scram-sha-256'\n", port, home))
	dummy.Close()
	if proc("pg_ctl", "-D", dir, "-l", filepath.Join(home, "log"), "-w", "start") != nil {
		t.Fatal("temporary TLS PostgreSQL failed to start")
	}
	local := fmt.Sprintf("host=%s port=%d sslmode=disable ", home, port)
	ctx := t.Context()
	conn, err := pgx.Connect(ctx, local+"dbname=postgres user=isa_setup")
	if err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{"CREATE DATABASE isa", "CREATE ROLE isa_runtime LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS"} {
		if _, err := conn.Exec(ctx, sql); err != nil {
			conn.Close(ctx)
			t.Fatal(err)
		}
	}
	conn.Close(ctx)
	db := &stageDatabase{admin: local + "dbname=isa user=isa_setup", runtime: local + "dbname=isa user=isa_runtime", certificate: file, port: port}
	db.conn, err = pgx.Connect(ctx, db.admin)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.conn.Close(context.Background()) })
	return db
}

func (db *stageDatabase) grant(t *testing.T, pool staging.Pool, d core.Deployment) string {
	t.Helper()
	login := pgx.Identifier{pool.Login}.Sanitize()
	password := rand.Text()
	_, err := db.conn.Exec(t.Context(), fmt.Sprintf("CREATE ROLE %s LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS INHERIT PASSWORD '%s'; GRANT isa_runtime TO %s WITH INHERIT TRUE, SET FALSE", login, password, login))
	if err != nil {
		t.Fatal("create scratch pool role")
	}
	if _, err := core.PoolAccess(t.Context(), db.admin, "allow", pool.Login, "STAGING", &d); err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("host=127.0.0.1 dbname=isa user=%s port=%d sslmode=verify-full sslrootcert=%s pool_max_conns=%d password=%s", pool.Login, db.port, db.certificate, pool.Connections, password)
}

func (db *stageDatabase) assertEncrypted(t *testing.T, p staging.Plan) {
	t.Helper()
	var n int
	var verified bool
	logins := []string{p.API.Login, p.Workers.Login}
	if p.Publisher != nil {
		logins = append(logins, p.Publisher.Login)
	}
	err := db.conn.QueryRow(t.Context(), `SELECT count(DISTINCT a.usename), bool_and(s.ssl AND s.bits>=128)
   FROM pg_stat_activity a JOIN pg_stat_ssl s USING(pid)
   WHERE a.datname='isa' AND a.usename = ANY($1::text[])`, logins).Scan(&n, &verified)
	if err != nil || n != len(logins) || !verified {
		t.Fatal("expected encrypted API and worker database sessions", n, err)
	}
}
