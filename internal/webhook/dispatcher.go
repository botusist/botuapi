package webhook

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	appstore "github.com/botuapi/server/internal/store"
)

type Dispatcher struct {
	secret []byte
	client *http.Client
	logger *slog.Logger
	wake   chan struct{}
	stop   context.CancelFunc
	done   chan struct{}
	mu     sync.Mutex
}

func New(secret string, logger *slog.Logger) *Dispatcher {
	return &Dispatcher{
		secret: []byte(secret),
		logger: logger,
		wake:   make(chan struct{}, 1),
		client: &http.Client{
			Timeout: 10 * time.Second,
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return errors.New("redirecionamentos de webhook nao sao permitidos")
			},
		},
	}
}

var retryDelays = []time.Duration{
	5 * time.Second,
	30 * time.Second,
	2 * time.Minute,
	10 * time.Minute,
	30 * time.Minute,
	2 * time.Hour,
	6 * time.Hour,
}

func (d *Dispatcher) Start(parent context.Context, store *appstore.Store) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.stop != nil {
		return
	}
	ctx, cancel := context.WithCancel(parent)
	d.stop = cancel
	d.done = make(chan struct{})
	go d.run(ctx, store)
}

func (d *Dispatcher) Stop() {
	d.mu.Lock()
	stop, done := d.stop, d.done
	d.stop, d.done = nil, nil
	d.mu.Unlock()
	if stop == nil {
		return
	}
	stop()
	select {
	case <-done:
	case <-time.After(12 * time.Second):
		d.logger.Warn("tempo esgotado ao encerrar entregador de webhooks")
	}
}

func (d *Dispatcher) Wake() {
	select {
	case d.wake <- struct{}{}:
	default:
	}
}

func (d *Dispatcher) run(ctx context.Context, store *appstore.Store) {
	defer close(d.done)
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-d.wake:
		}
		for d.deliverOne(ctx, store) {
		}
	}
}

func (d *Dispatcher) deliverOne(ctx context.Context, store *appstore.Store) bool {
	item, err := store.ClaimWebhookDelivery(ctx, time.Now().UTC())
	if errors.Is(err, appstore.ErrNotFound) || errors.Is(err, context.Canceled) {
		return false
	}
	if err != nil {
		d.logger.Error("falha ao consultar fila de webhooks", "error", err)
		return false
	}
	deliveryCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	err = d.Send(deliveryCtx, item.WebhookURL, item.EventID, item.EventType, item.Payload)
	cancel()
	if err == nil {
		if markErr := store.MarkWebhookDelivered(context.Background(), item.EventID, time.Now().UTC()); markErr != nil {
			d.logger.Error("falha ao confirmar entrega de webhook", "event_id", item.EventID, "error", markErr)
		}
		return true
	}
	var retryAt *time.Time
	if item.AttemptCount <= len(retryDelays) {
		next := time.Now().UTC().Add(retryDelays[item.AttemptCount-1])
		retryAt = &next
	}
	if markErr := store.MarkWebhookFailed(context.Background(), item.EventID, err.Error(), retryAt); markErr != nil {
		d.logger.Error("falha ao registrar tentativa de webhook", "event_id", item.EventID, "error", markErr)
	}
	d.logger.Warn("entrega de webhook falhou", "event_id", item.EventID, "attempt", item.AttemptCount,
		"webhook", RedactURL(item.WebhookURL), "will_retry", retryAt != nil, "error", err)
	return true
}

func ValidateURL(ctx context.Context, rawURL string) error {
	if rawURL == "" {
		return nil
	}
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("URL de webhook invalida: %w", err)
	}
	if parsed.Scheme != "https" && parsed.Scheme != "http" {
		return errors.New("webhook deve usar http ou https")
	}
	if parsed.User != nil {
		return errors.New("webhook nao pode conter credenciais na URL")
	}
	if parsed.Hostname() == "" {
		return errors.New("webhook sem hostname")
	}
	addresses, err := net.DefaultResolver.LookupIPAddr(ctx, parsed.Hostname())
	if err != nil {
		return fmt.Errorf("nao foi possivel resolver webhook: %w", err)
	}
	for _, address := range addresses {
		if !isPublic(address.IP) {
			return fmt.Errorf("webhook resolve para endereco nao publico: %s", address.IP)
		}
	}
	return nil
}

func isPublic(ip net.IP) bool {
	return ip != nil && !ip.IsLoopback() && !ip.IsPrivate() && !ip.IsUnspecified() &&
		!ip.IsMulticast() && !ip.IsLinkLocalUnicast() && !ip.IsLinkLocalMulticast()
}

func (d *Dispatcher) Send(ctx context.Context, rawURL, eventID, eventType string, body []byte) error {
	if rawURL == "" {
		return nil
	}
	if err := ValidateURL(ctx, rawURL); err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, rawURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	mac := hmac.New(sha256.New, d.secret)
	_, _ = mac.Write(body)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("User-Agent", "BotuAPI-Webhook/0.1")
	request.Header.Set("X-BotuAPI-Event-ID", eventID)
	request.Header.Set("X-BotuAPI-Event", eventType)
	request.Header.Set("X-BotuAPI-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	response, err := d.client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 64<<10))
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("webhook respondeu HTTP %s", strconv.Itoa(response.StatusCode))
	}
	return nil
}

func RedactURL(rawURL string) string {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return "invalid"
	}
	return strings.ToLower(parsed.Scheme) + "://" + parsed.Host
}
