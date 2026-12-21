package webauth

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/Authula/authula/core/cleanup"
	"github.com/Authula/authula/migrations"
	"github.com/Authula/authula/models"
	jwtplugin "github.com/Authula/authula/plugins/jwt"
	"github.com/Authula/authula/plugins/jwt/repositories"
	jwtservices "github.com/Authula/authula/plugins/jwt/services"
	jwtoptions "github.com/Authula/authula/plugins/jwt/types"
	authulaservices "github.com/Authula/authula/services"
)

const mcpJWTPluginName = "aura_mcp_" + "tokens"

// mcpTokenPlugin reuses Authula's maintained Ed25519/JWKS and rotating-refresh
// implementation without installing the JWT plugin's global post-login hook. That
// hook would mint unrelated bearer tokens on every cockpit login; MCP tokens must
// instead be audience-bound and issued only by the OAuth token endpoint below.
type mcpTokenPlugin struct {
	jwt     jwtservices.TokenService
	refresh jwtservices.RefreshTokenService
	keys    jwtservices.CacheService

	cleanupStop chan struct{}
	cleanupDone chan struct{}
	closeOnce   sync.Once
}

func newMCPTokenPlugin() *mcpTokenPlugin { return &mcpTokenPlugin{} }

func (*mcpTokenPlugin) Metadata() models.PluginMetadata {
	return models.PluginMetadata{
		ID:          mcpJWTPluginName,
		Version:     "1.0.0",
		Description: "Audience-bound OAuth tokens for Aura-owned MCP resources",
	}
}

func (*mcpTokenPlugin) Config() any { return map[string]any{"enabled": true} }

func (p *mcpTokenPlugin) Init(ctx *models.PluginContext) error {
	coreSession, ok := ctx.ServiceRegistry.Get(models.ServiceSession.String()).(authulaservices.SessionService)
	if !ok {
		return errors.New("webauth: Authula session service unavailable for MCP OAuth")
	}
	coreToken, ok := ctx.ServiceRegistry.Get(models.ServiceToken.String()).(authulaservices.TokenService)
	if !ok {
		return errors.New("webauth: Authula token service unavailable for MCP OAuth")
	}
	options := mcpTokenOptions()
	jwksRepo := repositories.NewBunJWKSRepository(ctx.DB)
	refreshRepo := repositories.NewRefreshTokenRepository(ctx.DB)
	keyService := jwtservices.NewKeyService(jwksRepo, ctx.Logger, coreToken)
	cacheService := jwtservices.NewCacheService(jwksRepo, nil, ctx.Logger, options.JWKSCacheTTL)
	if err := keyService.GenerateKeysIfMissing(context.Background()); err != nil {
		return fmt.Errorf("webauth: initialize MCP signing key: %w", err)
	}
	if _, err := keyService.RotateKeysIfNeeded(context.Background(), options.KeyRotationInterval,
		options.KeyRotationGracePeriod, cacheService.InvalidateCache); err != nil {
		return fmt.Errorf("webauth: rotate MCP signing key: %w", err)
	}
	if err := cacheService.InvalidateCache(context.Background()); err != nil {
		return fmt.Errorf("webauth: load MCP JWKS: %w", err)
	}

	tokens := &mcpTokenService{keys: keyService, jwks: cacheService, secrets: coreToken,
		accessTTL: options.ExpiresIn, refreshTTL: options.RefreshExpiresIn}
	p.jwt = tokens
	p.refresh = jwtservices.NewRefreshTokenService(ctx.Logger, ctx.EventBus, coreSession, tokens, refreshRepo,
		options.RefreshGracePeriod, options.ExpiresIn, options.RefreshExpiresIn)
	p.keys = cacheService
	p.startCleanup(options.CleanupInterval, keyService, p.refresh, ctx.Logger)
	return nil
}

// mcpTokenOptions keeps a rotated signing key verifying for as long as a refresh token it
// signed can live. Authula's default grace is one hour against a seven-day refresh token, so
// every 30-day rotation would strand each MCP client's refresh token and force it through
// OAuth again.
func mcpTokenOptions() jwtoptions.JWTPluginConfig {
	options := jwtoptions.JWTPluginConfig{Enabled: true}
	options.ApplyDefaults()
	options.KeyRotationGracePeriod = options.RefreshExpiresIn
	return options
}

type expiredKeyPurger interface {
	PurgeExpiredKeys(ctx context.Context) error
}

type expiredTokenCleaner interface {
	CleanupExpiredTokens(ctx context.Context) error
}

// startCleanup runs the purge Authula's own JWT plugin schedules in its Init (Authula #245,
// v1.52): this plugin builds the services by hand, so without it expired MCP refresh
// tokens and retired signing keys would pile up forever.
func (p *mcpTokenPlugin) startCleanup(interval time.Duration, keys expiredKeyPurger,
	tokens expiredTokenCleaner, logger models.Logger) {
	p.cleanupStop = make(chan struct{})
	p.cleanupDone = make(chan struct{})
	go cleanup.RunLoop(p.cleanupStop, p.cleanupDone, interval, func(ctx context.Context) {
		purgeExpiredMCPCredentials(ctx, keys, tokens, logger)
	})
}

func purgeExpiredMCPCredentials(ctx context.Context, keys expiredKeyPurger, tokens expiredTokenCleaner,
	logger models.Logger) {
	if err := keys.PurgeExpiredKeys(ctx); err != nil {
		logger.Error("webauth: purge expired MCP signing keys", "error", err)
	}
	if err := tokens.CleanupExpiredTokens(ctx); err != nil {
		logger.Error("webauth: purge expired MCP refresh tokens", "error", err)
	}
}

func (*mcpTokenPlugin) Migrations(provider string) []migrations.Migration {
	return jwtplugin.JWTMigrationsForProvider(provider)
}

func (*mcpTokenPlugin) DependsOn() []string { return nil }

// Close stops the cleanup loop; it is idempotent and safe before Init.
func (p *mcpTokenPlugin) Close() error {
	p.closeOnce.Do(func() {
		if p.cleanupStop != nil {
			close(p.cleanupStop)
			<-p.cleanupDone
		}
	})
	return nil
}
