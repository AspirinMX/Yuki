package mailer

import (
	"context"
	"crypto/tls"
	"fmt"
	"log/slog"
	"net"
	"net/smtp"
	"strings"
	"time"
)

// Config configures outbound transactional emails (verification & password reset).
// When Host is empty, emails are logged in development mode rather than failing.
type Config struct {
	Host     string
	Port     int
	Username string
	Password string
	From     string
}

// SMTPMailer sends transactional emails via SMTP or falls back to structured logging when unconfigured.
type SMTPMailer struct {
	cfg    Config
	logger *slog.Logger
}

func NewSMTPMailer(cfg Config, logger *slog.Logger) *SMTPMailer {
	if cfg.Port <= 0 {
		cfg.Port = 587
	}
	if strings.TrimSpace(cfg.From) == "" {
		cfg.From = "Yuki <no-reply@yuki.local>"
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &SMTPMailer{cfg: cfg, logger: logger}
}

func (m *SMTPMailer) SendVerificationEmail(ctx context.Context, toEmail, username, code string) error {
	subject := "Yuki 邮箱验证码 / Verify your email"
	body := fmt.Sprintf("你好 %s：\n\n你的 Yuki 邮箱验证码为：%s\n验证码 30 分钟内有效，请勿泄露给他人。\n", username, code)
	return m.send(ctx, toEmail, subject, body, "email_verify", code)
}

func (m *SMTPMailer) SendPasswordResetEmail(ctx context.Context, toEmail, username, code string) error {
	subject := "Yuki 重置密码验证码 / Password Reset"
	body := fmt.Sprintf("你好 %s：\n\n你正在重置 Yuki 账号密码，验证码为：%s\n验证码 15 分钟内有效。如非本人操作请忽略本邮件。\n", username, code)
	return m.send(ctx, toEmail, subject, body, "password_reset", code)
}

func (m *SMTPMailer) send(ctx context.Context, to, subject, body, kind, code string) error {
	host := strings.TrimSpace(m.cfg.Host)
	if host == "" {
		m.logger.Info("mailer_dev_fallback", "kind", kind, "to", to, "code", code)
		return nil
	}
	addr := fmt.Sprintf("%s:%d", host, m.cfg.Port)
	fromAddr := extractEnvelopeAddr(m.cfg.From)
	msg := fmt.Sprintf("From: %s\r\nTo: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n%s",
		m.cfg.From, to, subject, body)

	dialer := &net.Dialer{Timeout: 10 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return fmt.Errorf("smtp dial: %w", err)
	}
	var client *smtp.Client
	if m.cfg.Port == 465 {
		tlsConn := tls.Client(conn, &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12})
		client, err = smtp.NewClient(tlsConn, host)
	} else {
		client, err = smtp.NewClient(conn, host)
		if err == nil {
			if ok, _ := client.Extension("STARTTLS"); ok {
				_ = client.StartTLS(&tls.Config{ServerName: host, MinVersion: tls.VersionTLS12})
			}
		}
	}
	if err != nil {
		_ = conn.Close()
		return fmt.Errorf("smtp client: %w", err)
	}
	defer client.Close()

	if m.cfg.Username != "" {
		auth := smtp.PlainAuth("", m.cfg.Username, m.cfg.Password, host)
		if err := client.Auth(auth); err != nil {
			return fmt.Errorf("smtp auth: %w", err)
		}
	}
	if err := client.Mail(fromAddr); err != nil {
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
	if err := w.Close(); err != nil {
		return err
	}
	return client.Quit()
}

func extractEnvelopeAddr(from string) string {
	start := strings.IndexByte(from, '<')
	end := strings.IndexByte(from, '>')
	if start >= 0 && end > start {
		return strings.TrimSpace(from[start+1 : end])
	}
	return strings.TrimSpace(from)
}
