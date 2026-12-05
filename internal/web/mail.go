package web

import (
	"crypto/tls"
	"fmt"
	"net/smtp"
	"strings"
)

// sendSMTP delivers a plain-text mail via an SMTP server. The configuration
// mirrors DokuWiki's $conf['smtp'] settings (server, port, user, password,
// TLS), with a sensible default of port 25.
func sendSMTP(cfg MailConfig, to, subject, body string) error {
	server := cfg.SMTP
	port := cfg.SMTPPort
	if port == 0 {
		port = 25
	}
	addr := fmt.Sprintf("%s:%d", server, port)
	from := cfg.From
	if from == "" {
		from = "noreply@localhost"
	}
	msg := strings.Join([]string{
		"From: " + from,
		"To: " + to,
		"Subject: " + subject,
		"MIME-Version: 1.0",
		"Content-Type: text/plain; charset=utf-8",
		"",
		body,
	}, "\r\n")
	var auth smtp.Auth
	if cfg.SMTPUser != "" {
		auth = smtp.PlainAuth("", cfg.SMTPUser, cfg.SMTPPassword, server)
	}
	if cfg.SMTPTLS {
		conn, err := tls.Dial("tcp", addr, &tls.Config{ServerName: server, MinVersion: tls.VersionTLS12})
		if err != nil {
			return fmt.Errorf("mail: TLS connect: %w", err)
		}
		defer conn.Close()
		client, err := smtp.NewClient(conn, server)
		if err != nil {
			return err
		}
		defer client.Close()
		if auth != nil {
			if err := client.Auth(auth); err != nil {
				return err
			}
		}
		if err := client.Mail(from); err != nil {
			return err
		}
		if err := client.Rcpt(to); err != nil {
			return err
		}
		w, err := client.Data()
		if err != nil {
			return err
		}
		if _, err := w.Write([]byte(msg)); err != nil {
			return err
		}
		return w.Close()
	}
	return smtp.SendMail(addr, auth, from, []string{to}, []byte(msg))
}
