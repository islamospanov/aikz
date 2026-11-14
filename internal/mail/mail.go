// Package mail отправляет письма через SMTP. Без настроек только пишет в лог.
package mail

import (
	"encoding/base64"
	"fmt"
	"log/slog"
	"mime"
	"net"
	"net/smtp"
	"strings"
)

type Mailer struct {
	Addr     string // host:port, пусто — почта выключена
	User     string
	Password string
	From     string
}

func (m *Mailer) Enabled() bool { return m != nil && m.Addr != "" && m.From != "" }

// Send отправляет письмо простым текстом. replyTo может быть пустым.
func (m *Mailer) Send(to, replyTo, subject, body string) error {
	if !m.Enabled() {
		slog.Info("почта выключена, письмо не отправлено", "to", to, "subject", subject)
		return nil
	}
	clean := strings.NewReplacer("\r", " ", "\n", " ").Replace
	var msg strings.Builder
	fmt.Fprintf(&msg, "From: %s\r\nTo: %s\r\n", clean(m.From), clean(to))
	if replyTo != "" {
		fmt.Fprintf(&msg, "Reply-To: %s\r\n", clean(replyTo))
	}
	fmt.Fprintf(&msg, "Subject: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: base64\r\n\r\n",
		mime.QEncoding.Encode("utf-8", clean(subject)))
	enc := base64.StdEncoding.EncodeToString([]byte(body))
	for len(enc) > 76 {
		msg.WriteString(enc[:76] + "\r\n")
		enc = enc[76:]
	}
	msg.WriteString(enc + "\r\n")

	var auth smtp.Auth
	if m.User != "" {
		host, _, _ := net.SplitHostPort(m.Addr)
		auth = smtp.PlainAuth("", m.User, m.Password, host)
	}
	return smtp.SendMail(m.Addr, auth, m.From, []string{to}, []byte(msg.String()))
}
