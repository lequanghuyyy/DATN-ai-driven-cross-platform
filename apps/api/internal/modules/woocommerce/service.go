package woocommerce

import (
	"context"
	"errors"
	"net/url"
	"strings"

	"github.com/lequanghuyyy/DATT-ai-driven-cross-platform/apps/api/internal/config"
)

type Service struct {
	Config config.WooCommerceConfig
	Repo   *Repository
	Client *APIClient
}

func NewService(cfg config.WooCommerceConfig, repo *Repository, client *APIClient) *Service {
	return &Service{Config: cfg, Repo: repo, Client: client}
}

func (s *Service) Status(ctx context.Context) (Status, error) {
	if s == nil || s.Repo == nil {
		return Status{}, ErrUnavailable
	}
	status, err := s.Repo.Status(ctx)
	if err != nil {
		return Status{}, err
	}
	status.Enabled = s.Config.Enabled
	status.Configured = s.configured()
	status.Environment = "development"
	status.AuthMode = s.authMode()
	status.CallbackConfigured = strings.TrimSpace(s.Config.CallbackURL) != ""
	status.WriteEnabled = s.Config.InventoryWriteEnabled
	status.OrderImportEnabled = s.Config.OrderImportEnabled
	status.ProductWriteEnabled = s.Config.ProductWriteEnabled
	status.OrderWriteEnabled = s.Config.OrderWriteEnabled
	return status, nil
}

func (s *Service) Connect(ctx context.Context) (Status, error) {
	if err := s.requireClient(); err != nil {
		return Status{}, err
	}
	evidence, err := s.Client.VerifyStore(ctx)
	if err != nil {
		s.markFailure(ctx, err)
		return Status{}, err
	}
	return s.Repo.Register(ctx, evidence)
}

func (s *Service) Verify(ctx context.Context) (Status, error) {
	if err := s.requireClient(); err != nil {
		return Status{}, err
	}
	exists, origin, err := s.Repo.Existing(ctx)
	if err != nil {
		return Status{}, err
	}
	if !exists {
		return Status{}, ErrNotConnected
	}
	if s.Client.origin == nil || origin != s.Client.origin.String() {
		return Status{}, ErrStoreConflict
	}
	evidence, err := s.Client.VerifyStore(ctx)
	if err != nil {
		s.markFailure(ctx, err)
		return Status{}, err
	}
	return s.Repo.Register(ctx, evidence)
}

func (s *Service) Disconnect(ctx context.Context) (Status, error) {
	if s == nil || s.Repo == nil {
		return Status{}, ErrUnavailable
	}
	if err := s.Repo.Disconnect(ctx); err != nil {
		return Status{}, err
	}
	return s.Status(ctx)
}

func (s *Service) Diagnostics(ctx context.Context) (Diagnostic, error) {
	if s == nil || s.Repo == nil {
		return Diagnostic{}, ErrUnavailable
	}
	status, err := s.Status(ctx)
	if err != nil {
		return Diagnostic{}, err
	}
	diagnostic := Diagnostic{Enabled: s.Config.Enabled, AuthMode: s.authMode(), LastVerifiedAt: status.LastVerifiedAt}
	if parsed, parseErr := url.Parse(s.Config.BaseURL); parseErr == nil && parsed != nil {
		diagnostic.EndpointHost = parsed.Hostname()
	}
	if !s.Config.Enabled {
		diagnostic.ErrorCode = "DISABLED"
		return diagnostic, nil
	}
	if s.Client == nil {
		diagnostic.ErrorCode = "NOT_CONFIGURED"
		return diagnostic, nil
	}
	evidence, checkErr := s.Client.VerifyStore(ctx)
	if checkErr != nil {
		var verificationErr *VerificationError
		if errors.As(checkErr, &verificationErr) {
			diagnostic.ErrorCode, diagnostic.FailedStep = verificationErr.Code, verificationErr.Step
		} else {
			diagnostic.ErrorCode, diagnostic.FailedStep = "VERIFY_FAILED", "connection"
		}
		return diagnostic, nil
	}
	diagnostic.OK, diagnostic.Evidence = true, &evidence
	return diagnostic, nil
}

func (s *Service) requireClient() error {
	if s == nil || s.Repo == nil {
		return ErrUnavailable
	}
	if !s.Config.Enabled || !s.configured() || s.Client == nil {
		return ErrDisabled
	}
	return nil
}

func (s *Service) configured() bool {
	return s != nil && s.Config.Enabled && s.Config.BaseURL != "" && s.Config.ConsumerKey != "" && s.Config.ConsumerSecret != "" && s.Config.WebhookSecret != "" && s.Config.CallbackURL != ""
}

func (s *Service) authMode() string {
	if parsed, err := url.Parse(s.Config.BaseURL); err == nil && parsed.Scheme == "https" {
		return "basic_tls"
	}
	if s.Config.BaseURL != "" {
		return "oauth1a_header"
	}
	return "unconfigured"
}

func (s *Service) markFailure(ctx context.Context, err error) {
	if s == nil || s.Repo == nil {
		return
	}
	code := "VERIFY_FAILED"
	var verificationErr *VerificationError
	if errors.As(err, &verificationErr) && safeErrorCode(verificationErr.Code) {
		code = verificationErr.Code
	}
	_ = s.Repo.MarkFailure(ctx, code)
}
