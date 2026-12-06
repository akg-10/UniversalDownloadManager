package tgauth

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/akg-10/UniversalDownloadManager/pkg/tgbridge"
	"github.com/akg-10/UniversalDownloadManager/pkg/tgscraper"

	"github.com/gotd/td/session"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/auth"
	"github.com/gotd/td/telegram/auth/qrlogin"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
	"rsc.io/qr"
)

type State string

const (
	StateDisconnected     State = "Disconnected"
	StateNeedsCredentials State = "NeedsCredentials"
	StateConnecting       State = "Connecting"
	StateAwaitingQR       State = "AwaitingQR"
	StateAwaitingPhone    State = "AwaitingPhone"
	StateAwaitingCode     State = "AwaitingCode"
	StateAwaiting2FA      State = "Awaiting2FA"
	StateConnected        State = "Connected"
	StateFloodWait        State = "FloodWait"
	StateError            State = "Error"
)

type Config struct {
	APIID   int    `json:"api_id"`
	APIHash string `json:"api_hash"`
}

type StatusSnapshot struct {
	State          State  `json:"state"`
	Message        string `json:"message,omitempty"`
	Error          string `json:"error,omitempty"`
	UserFirstName  string `json:"user_first_name,omitempty"`
	Username       string `json:"username,omitempty"`
	Phone          string `json:"phone,omitempty"`
	QRImageDataURL string `json:"qr_image_data_url,omitempty"`
	QRExpiresAt    int64  `json:"qr_expires_at,omitempty"`
	CodeSentVia    string `json:"code_sent_via,omitempty"`
	PasswordHint   string `json:"password_hint,omitempty"`
	FloodWaitSec   int    `json:"flood_wait_sec,omitempty"`
	HasCredentials bool   `json:"has_credentials"`
	APIID          int    `json:"api_id,omitempty"`
}

type authCommand struct {
	kind     string // "qr", "send_code", "verify_code", "verify_2fa", "logout"
	phone    string
	code     string
	password string
	respCh   chan error
}

// Manager owns the Telegram MTProto client lifecycle, auth state machine, and media/scraper helpers.
type Manager struct {
	mu             sync.RWMutex
	dataDir        string
	configPath     string
	sessionPath    string
	defaultAPIID   int
	defaultAPIHash string
	cfg            Config

	status    StatusSnapshot
	parentCtx context.Context
	runCancel context.CancelFunc

	client    *telegram.Client
	tgRaw     *tg.Client
	resolver  *tgbridge.Resolver
	scraper   *tgscraper.ChannelScraper
	dcClients map[int]*tg.Client
	dcMu      sync.RWMutex

	cmdCh         chan authCommand
	pendingPhone  string
	pendingHash   string
}

func NewManager(parentCtx context.Context, dataDir string, defaultAPIID int, defaultAPIHash string) *Manager {
	_ = os.MkdirAll(dataDir, 0700)
	m := &Manager{
		dataDir:        dataDir,
		configPath:     filepath.Join(dataDir, "config.json"),
		sessionPath:    filepath.Join(dataDir, "session.json"),
		defaultAPIID:   defaultAPIID,
		defaultAPIHash: defaultAPIHash,
		parentCtx:      parentCtx,
		dcClients:      make(map[int]*tg.Client),
		cmdCh:          make(chan authCommand, 8),
	}
	m.loadConfig()
	return m
}

func (m *Manager) loadConfig() {
	var cfg Config
	if data, err := os.ReadFile(m.configPath); err == nil {
		_ = json.Unmarshal(data, &cfg)
	}
	if cfg.APIID == 0 || cfg.APIHash == "" {
		cfg.APIID = m.defaultAPIID
		cfg.APIHash = m.defaultAPIHash
	}
	m.mu.Lock()
	m.cfg = cfg
	m.status.HasCredentials = cfg.APIID != 0 && cfg.APIHash != ""
	m.status.APIID = cfg.APIID
	if !m.status.HasCredentials {
		m.status.State = StateNeedsCredentials
		m.status.Message = "Enter Telegram API ID & Hash to enable Telegram downloads"
	} else {
		m.status.State = StateDisconnected
	}
	m.mu.Unlock()
}

func (m *Manager) Start() {
	m.mu.RLock()
	hasCreds := m.cfg.APIID != 0 && m.cfg.APIHash != ""
	m.mu.RUnlock()
	if !hasCreds {
		return
	}
	m.restartClient()
}

func (m *Manager) SetCredentials(apiID int, apiHash string) error {
	apiHash = strings.TrimSpace(apiHash)
	if apiID <= 0 || apiHash == "" {
		return errors.New("valid API ID and API Hash are required")
	}

	cfg := Config{APIID: apiID, APIHash: apiHash}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(m.configPath, data, 0600); err != nil {
		return err
	}

	m.mu.Lock()
	m.cfg = cfg
	m.status.HasCredentials = true
	m.status.APIID = apiID
	m.status.Error = ""
	m.mu.Unlock()

	m.restartClient()
	return nil
}

func (m *Manager) GetStatus() StatusSnapshot {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.status
}

func (m *Manager) Reconnect() {
	m.mu.RLock()
	hasCreds := m.cfg.APIID != 0 && m.cfg.APIHash != ""
	m.mu.RUnlock()
	if !hasCreds {
		return
	}
	m.restartClient()
}

func (m *Manager) restartClient() {
	m.mu.Lock()
	if m.runCancel != nil {
		m.runCancel()
	}
	runCtx, cancel := context.WithCancel(m.parentCtx)
	m.runCancel = cancel
	apiID := m.cfg.APIID
	apiHash := m.cfg.APIHash
	m.tgRaw = nil
	m.resolver = nil
	m.scraper = nil
	m.dcMu.Lock()
	m.dcClients = make(map[int]*tg.Client)
	m.dcMu.Unlock()

	m.status.State = StateConnecting
	m.status.Message = "Connecting to Telegram..."
	m.status.Error = ""
	m.mu.Unlock()

	go m.runLoop(runCtx, apiID, apiHash)
}

func (m *Manager) runLoop(ctx context.Context, apiID int, apiHash string) {
	for {
		if ctx.Err() != nil {
			return
		}

		dispatcher := tg.NewUpdateDispatcher()
		loggedInCh := qrlogin.OnLoginToken(dispatcher)

		client := telegram.NewClient(apiID, apiHash, telegram.Options{
			SessionStorage: &session.FileStorage{Path: m.sessionPath},
			UpdateHandler:  dispatcher,
		})

		m.mu.Lock()
		m.client = client
		m.mu.Unlock()

		err := client.Run(ctx, func(cCtx context.Context) error {
			authStatus, err := client.Auth().Status(cCtx)
			if err != nil {
				if isSessionInvalidErr(err) {
					_ = os.Remove(m.sessionPath)
					m.setErrorState(StateDisconnected, "Your Telegram session expired. Please sign in again.", "")
				} else {
					m.setHumanError(err)
					return err
				}
			}

			if authStatus == nil || !authStatus.Authorized {
				m.mu.Lock()
				if m.status.State != StateAwaitingQR && m.status.State != StateAwaitingCode && m.status.State != StateAwaiting2FA {
					m.status.State = StateDisconnected
					if m.status.Message == "Connecting to Telegram..." {
						m.status.Message = "Not signed in to Telegram"
					}
				}
				m.mu.Unlock()

				// Wait for interactive login commands from the UI while keeping MTProto transport warm
				if err := m.handleAuthCommands(cCtx, client, apiID, apiHash, loggedInCh); err != nil {
					return err
				}
			}

			// Authorized! Initialize pooling, resolver, scraper
			if err := m.initAuthorizedSession(cCtx, client); err != nil {
				return err
			}

			// Stay connected and listen for logout/reconnect commands
			for {
				select {
				case <-cCtx.Done():
					return nil
				case cmd := <-m.cmdCh:
					if cmd.kind == "logout" {
						_, _ = client.API().AuthLogOut(cCtx)
						_ = os.Remove(m.sessionPath)
						m.mu.Lock()
						m.tgRaw = nil
						m.resolver = nil
						m.scraper = nil
						m.status.UserFirstName = ""
						m.status.Username = ""
						m.status.Phone = ""
						m.status.QRImageDataURL = ""
						m.status.State = StateDisconnected
						m.status.Message = "Signed out of Telegram"
						m.status.Error = ""
						m.mu.Unlock()
						cmd.respCh <- nil
						return errors.New("logged_out")
					} else if cmd.respCh != nil {
						cmd.respCh <- errors.New("already signed in")
					}
				}
			}
		})

		if ctx.Err() != nil {
			return
		}
		if err != nil {
			if err.Error() == "logged_out" {
				// Restart clean unauthenticated transport
				time.Sleep(300 * time.Millisecond)
				continue
			}
			m.setHumanError(err)
			select {
			case <-ctx.Done():
				return
			case <-time.After(4 * time.Second):
			}
		}
	}
}

func (m *Manager) handleAuthCommands(
	ctx context.Context,
	client *telegram.Client,
	apiID int,
	apiHash string,
	loggedInCh qrlogin.LoggedIn,
) error {
	authClient := auth.NewClient(client.API(), rand.Reader, apiID, apiHash)

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case cmd := <-m.cmdCh:
			switch cmd.kind {
			case "qr":
				err := m.runQRFlow(ctx, client, authClient, apiID, apiHash, loggedInCh, cmd.respCh)
				if err == nil {
					return nil // Authorized!
				}
				if errors.Is(err, context.Canceled) {
					return err
				}
			case "send_code":
				sent, err := authClient.SendCode(ctx, cmd.phone, auth.SendCodeOptions{})
				if err != nil {
					m.setHumanError(err)
					cmd.respCh <- errors.New(m.GetStatus().Error)
					continue
				}
				var hash, sentVia string
				switch s := sent.(type) {
				case *tg.AuthSentCode:
					hash = s.PhoneCodeHash
					sentVia = describeSentCodeType(s.Type)
				default:
					cmd.respCh <- errors.New("unexpected Telegram auth response")
					continue
				}
				m.mu.Lock()
				m.pendingPhone = cmd.phone
				m.pendingHash = hash
				m.status.State = StateAwaitingCode
				m.status.Phone = cmd.phone
				m.status.CodeSentVia = sentVia
				m.status.Message = sentVia
				m.status.Error = ""
				m.mu.Unlock()
				cmd.respCh <- nil

			case "verify_code":
				m.mu.RLock()
				phone := m.pendingPhone
				hash := m.pendingHash
				m.mu.RUnlock()
				if phone == "" || hash == "" {
					cmd.respCh <- errors.New("no pending verification code; enter your phone number first")
					continue
				}
				_, err := authClient.SignIn(ctx, phone, strings.TrimSpace(cmd.code), hash)
				if err != nil {
					if isPasswordNeeded(err) {
						m.enter2FAState(ctx, client)
						cmd.respCh <- nil
						continue
					}
					m.setHumanError(err)
					cmd.respCh <- errors.New(m.GetStatus().Error)
					continue
				}
				cmd.respCh <- nil
				return nil // Authorized!

			case "verify_2fa":
				_, err := authClient.Password(ctx, cmd.password)
				if err != nil {
					m.setHumanError(err)
					cmd.respCh <- errors.New(m.GetStatus().Error)
					continue
				}
				cmd.respCh <- nil
				return nil // Authorized!

			case "logout":
				_ = os.Remove(m.sessionPath)
				cmd.respCh <- nil
			}
		}
	}
}

func (m *Manager) runQRFlow(
	ctx context.Context,
	client *telegram.Client,
	authClient *auth.Client,
	apiID int,
	apiHash string,
	loggedInCh qrlogin.LoggedIn,
	initialResp chan error,
) error {
	qrCtx, qrCancel := context.WithCancel(ctx)
	defer qrCancel()

	// Allow canceling QR if user switches to phone login
	errCh := make(chan error, 1)
	go func() {
		q := qrlogin.NewQR(client.API(), apiID, apiHash, qrlogin.Options{})
		_, err := q.Auth(qrCtx, loggedInCh, func(showCtx context.Context, token qrlogin.Token) error {
			code, err := qr.Encode(token.URL(), qr.M)
			if err != nil {
				return err
			}
			pngBytes := code.PNG()
			dataURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes)

			m.mu.Lock()
			m.status.State = StateAwaitingQR
			m.status.QRImageDataURL = dataURL
			m.status.QRExpiresAt = token.Expires().Unix()
			m.status.Message = "Scan this QR code in Telegram: Settings -> Devices -> Link Desktop Device"
			m.status.Error = ""
			m.mu.Unlock()

			if initialResp != nil {
				select {
				case initialResp <- nil:
				default:
				}
				initialResp = nil
			}
			return nil
		})
		errCh <- err
	}()

	for {
		select {
		case err := <-errCh:
			if err == nil {
				return nil
			}
			if isPasswordNeeded(err) {
				m.enter2FAState(ctx, client)
				return err
			}
			if initialResp != nil {
				initialResp <- err
			}
			if !errors.Is(err, context.Canceled) {
				m.setHumanError(err)
			}
			return err

		case cmd := <-m.cmdCh:
			// User switched to phone login or requested another action while QR was open
			qrCancel()
			<-errCh
			// Re-queue command for handleAuthCommands
			m.cmdCh <- cmd
			return errors.New("qr_canceled")
		}
	}
}

func (m *Manager) enter2FAState(ctx context.Context, client *telegram.Client) {
	hint := ""
	if pwd, err := client.API().AccountGetPassword(ctx); err == nil {
		hint = pwd.Hint
	}
	m.mu.Lock()
	m.status.State = StateAwaiting2FA
	m.status.PasswordHint = hint
	m.status.Message = "Two-Step Verification password required"
	m.status.Error = ""
	m.mu.Unlock()
}

func (m *Manager) initAuthorizedSession(ctx context.Context, client *telegram.Client) error {
	pool, err := client.Pool(32)
	var raw *tg.Client
	if err == nil {
		raw = tg.NewClient(pool)
	} else {
		raw = client.API()
	}

	resolver := tgbridge.NewResolver(client.API())
	_ = resolver.PopulateDialogs(ctx)
	scraper := tgscraper.NewChannelScraper(client.API())

	user, err := client.Self(ctx)
	if err != nil {
		return err
	}

	m.mu.Lock()
	m.tgRaw = raw
	m.resolver = resolver
	m.scraper = scraper
	m.status.State = StateConnected
	m.status.UserFirstName = user.FirstName
	m.status.Username = user.Username
	m.status.Phone = user.Phone
	m.status.QRImageDataURL = ""
	m.status.Error = ""
	m.status.Message = "Connected to Telegram"
	m.mu.Unlock()

	return nil
}

func (m *Manager) StartQRLogin() error {
	return m.sendCommand(authCommand{kind: "qr"})
}

func (m *Manager) SendCode(phone string) error {
	phone = strings.TrimSpace(phone)
	if phone == "" {
		return errors.New("phone number is required (include country code, e.g. +1...)")
	}
	return m.sendCommand(authCommand{kind: "send_code", phone: phone})
}

func (m *Manager) VerifyCode(code string) error {
	if strings.TrimSpace(code) == "" {
		return errors.New("verification code is required")
	}
	return m.sendCommand(authCommand{kind: "verify_code", code: code})
}

func (m *Manager) Verify2FA(password string) error {
	if password == "" {
		return errors.New("2FA password is required")
	}
	return m.sendCommand(authCommand{kind: "verify_2fa", password: password})
}

func (m *Manager) Logout() error {
	return m.sendCommand(authCommand{kind: "logout"})
}

func (m *Manager) sendCommand(cmd authCommand) error {
	m.mu.RLock()
	hasCreds := m.cfg.APIID != 0 && m.cfg.APIHash != ""
	m.mu.RUnlock()
	if !hasCreds {
		return errors.New("Telegram API credentials not configured")
	}

	cmd.respCh = make(chan error, 1)
	select {
	case m.cmdCh <- cmd:
	case <-time.After(3 * time.Second):
		return errors.New("Telegram client is busy; please try again")
	}

	select {
	case err := <-cmd.respCh:
		return err
	case <-time.After(30 * time.Second):
		return errors.New("Telegram request timed out")
	}
}

func (m *Manager) ScrapeChannel(ctx context.Context, chURL string, limit int) ([]tgscraper.ScrapedMediaItem, error) {
	m.mu.RLock()
	scraper := m.scraper
	st := m.status.State
	m.mu.RUnlock()

	if scraper == nil || st != StateConnected {
		return nil, errors.New("Telegram is not connected. Please sign in first.")
	}
	return scraper.ScrapeChannel(ctx, chURL, limit)
}

func (m *Manager) StreamFile(ctx context.Context, targetLink string, w http.ResponseWriter, r *http.Request) {
	m.mu.RLock()
	resolver := m.resolver
	raw := m.tgRaw
	st := m.status.State
	m.mu.RUnlock()

	if resolver == nil || raw == nil || st != StateConnected {
		http.Error(w, "Telegram is not signed in or still connecting", http.StatusServiceUnavailable)
		return
	}

	meta, err := resolver.ResolveLink(ctx, targetLink)
	if err != nil {
		http.Error(w, fmt.Sprintf("resolve error: %v", err), http.StatusNotFound)
		return
	}

	tgbridge.StreamTelegramFile(ctx, raw, m.getDCClient, meta, w, r)
}

func (m *Manager) getDCClient(ctx context.Context, dcID int) (*tg.Client, error) {
	m.mu.RLock()
	client := m.client
	m.mu.RUnlock()
	if client == nil {
		return nil, errors.New("telegram client not active")
	}

	m.dcMu.RLock()
	c, ok := m.dcClients[dcID]
	m.dcMu.RUnlock()
	if ok {
		return c, nil
	}

	m.dcMu.Lock()
	defer m.dcMu.Unlock()
	if c, ok := m.dcClients[dcID]; ok {
		return c, nil
	}

	invoker, err := client.DC(ctx, dcID, 32)
	if err != nil {
		invoker, err = client.MediaOnly(ctx, dcID, 32)
		if err != nil {
			return nil, err
		}
	}
	c = tg.NewClient(invoker)
	m.dcClients[dcID] = c
	return c, nil
}

func (m *Manager) setErrorState(state State, msg, errMsg string) {
	m.mu.Lock()
	m.status.State = state
	m.status.Message = msg
	m.status.Error = errMsg
	m.mu.Unlock()
}

func (m *Manager) setHumanError(err error) {
	if err == nil {
		return
	}
	var rpcErr *tgerr.Error
	if errors.As(err, &rpcErr) {
		switch {
		case rpcErr.IsType("FLOOD_WAIT"):
			m.mu.Lock()
			m.status.State = StateFloodWait
			m.status.FloodWaitSec = rpcErr.Argument
			m.status.Error = fmt.Sprintf("Telegram rate limit reached. Try again in %ds.", rpcErr.Argument)
			m.mu.Unlock()
			return
		case rpcErr.IsCode(401) || rpcErr.IsType("AUTH_KEY_UNREGISTERED") || rpcErr.IsType("SESSION_REVOKED"):
			_ = os.Remove(m.sessionPath)
			m.setErrorState(StateDisconnected, "Session expired or signed out from another device.", "Please sign in again.")
			return
		case rpcErr.IsType("PHONE_CODE_EXPIRED"):
			m.setErrorState(StateAwaitingPhone, "Verification code expired.", "Code expired. Please request a new code.")
			return
		case rpcErr.IsType("PHONE_CODE_INVALID"):
			m.mu.Lock()
			m.status.Error = "Invalid verification code. Please check and try again."
			m.mu.Unlock()
			return
		case rpcErr.IsType("PASSWORD_HASH_INVALID"):
			m.mu.Lock()
			m.status.Error = "Incorrect 2FA password. Please try again."
			m.mu.Unlock()
			return
		case rpcErr.IsType("PHONE_NUMBER_INVALID"):
			m.setErrorState(StateAwaitingPhone, "", "Invalid phone number. Include country code (e.g. +14155552671).")
			return
		}
	}
	m.setErrorState(StateError, "Connection error", err.Error())
}

func isSessionInvalidErr(err error) bool {
	return tgerr.Is(err, "AUTH_KEY_UNREGISTERED", "SESSION_REVOKED", "USER_DEACTIVATED")
}

func isPasswordNeeded(err error) bool {
	return errors.Is(err, auth.ErrPasswordAuthNeeded) ||
		tgerr.Is(err, "SESSION_PASSWORD_NEEDED") ||
		strings.Contains(err.Error(), "SESSION_PASSWORD_NEEDED")
}

func describeSentCodeType(t tg.AuthSentCodeTypeClass) string {
	switch t.(type) {
	case *tg.AuthSentCodeTypeApp:
		return "Code sent to your Telegram app on another device"
	case *tg.AuthSentCodeTypeSMS:
		return "Code sent via SMS to your phone"
	case *tg.AuthSentCodeTypeCall:
		return "Telegram is calling you with the code"
	default:
		return "Verification code sent"
	}
}
