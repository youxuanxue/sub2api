package service

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/stretchr/testify/require"
)

type emailVerifyTestUserRepo struct {
	mu    sync.Mutex
	next  int64
	users map[int64]*User
}

func newEmailVerifyTestUserRepo() *emailVerifyTestUserRepo {
	return &emailVerifyTestUserRepo{
		next:  100,
		users: make(map[int64]*User),
	}
}

func cloneEmailVerifyUser(u *User) *User {
	if u == nil {
		return nil
	}
	cp := *u
	if u.EmailVerifiedAt != nil {
		ts := *u.EmailVerifiedAt
		cp.EmailVerifiedAt = &ts
	}
	return &cp
}

func (r *emailVerifyTestUserRepo) Create(_ context.Context, user *User) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, existing := range r.users {
		if existing.Email == user.Email {
			return ErrEmailExists
		}
	}
	if user.ID == 0 {
		r.next++
		user.ID = r.next
	}
	r.users[user.ID] = cloneEmailVerifyUser(user)
	return nil
}

func (r *emailVerifyTestUserRepo) CreateWithEmailAliasGuard(ctx context.Context, user *User) error {
	return r.Create(ctx, user)
}

func (r *emailVerifyTestUserRepo) GetByID(_ context.Context, id int64) (*User, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	u, ok := r.users[id]
	if !ok {
		return nil, ErrUserNotFound
	}
	return cloneEmailVerifyUser(u), nil
}

func (r *emailVerifyTestUserRepo) GetByIDIncludeDeleted(ctx context.Context, id int64) (*User, error) {
	return r.GetByID(ctx, id)
}

func (r *emailVerifyTestUserRepo) GetByEmail(_ context.Context, email string) (*User, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, u := range r.users {
		if u.Email == email {
			return cloneEmailVerifyUser(u), nil
		}
	}
	return nil, ErrUserNotFound
}

func (r *emailVerifyTestUserRepo) GetFirstAdmin(context.Context) (*User, error) {
	return nil, ErrUserNotFound
}

func (r *emailVerifyTestUserRepo) Update(_ context.Context, user *User, fields UserUpdateFields) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	existing, ok := r.users[user.ID]
	if !ok {
		return ErrUserNotFound
	}
	if fields.Email {
		for id, other := range r.users {
			if id != user.ID && other.Email == user.Email {
				return ErrEmailExists
			}
		}
		existing.Email = user.Email
	}
	if fields.EmailVerificationRequired {
		existing.EmailVerificationRequired = user.EmailVerificationRequired
	}
	if fields.EmailVerifiedAt {
		if user.EmailVerifiedAt == nil {
			existing.EmailVerifiedAt = nil
		} else {
			ts := *user.EmailVerifiedAt
			existing.EmailVerifiedAt = &ts
		}
	}
	if fields.PasswordHash {
		existing.PasswordHash = user.PasswordHash
	}
	if fields.Status {
		existing.Status = user.Status
	}
	if fields.Role {
		existing.Role = user.Role
	}
	return nil
}

func (r *emailVerifyTestUserRepo) Delete(context.Context, int64) error { return nil }
func (r *emailVerifyTestUserRepo) GetUserAvatar(context.Context, int64) (*UserAvatar, error) {
	return nil, nil
}
func (r *emailVerifyTestUserRepo) UpsertUserAvatar(context.Context, int64, UpsertUserAvatarInput) (*UserAvatar, error) {
	return nil, nil
}
func (r *emailVerifyTestUserRepo) DeleteUserAvatar(context.Context, int64) error { return nil }
func (r *emailVerifyTestUserRepo) List(context.Context, pagination.PaginationParams) ([]User, *pagination.PaginationResult, error) {
	return nil, &pagination.PaginationResult{}, nil
}
func (r *emailVerifyTestUserRepo) ListWithFilters(context.Context, pagination.PaginationParams, UserListFilters) ([]User, *pagination.PaginationResult, error) {
	return nil, &pagination.PaginationResult{}, nil
}
func (r *emailVerifyTestUserRepo) GetLatestUsedAtByUserIDs(context.Context, []int64) (map[int64]*time.Time, error) {
	return nil, nil
}
func (r *emailVerifyTestUserRepo) GetLatestUsedAtByUserID(context.Context, int64) (*time.Time, error) {
	return nil, nil
}
func (r *emailVerifyTestUserRepo) UpdateUserLastActiveAt(context.Context, int64, time.Time) error {
	return nil
}
func (r *emailVerifyTestUserRepo) UpdateBalance(context.Context, int64, float64) error { return nil }
func (r *emailVerifyTestUserRepo) DeductBalance(context.Context, int64, float64) error { return nil }
func (r *emailVerifyTestUserRepo) AddTotalRecharged(context.Context, int64, float64) error {
	return nil
}
func (r *emailVerifyTestUserRepo) AdjustBalance(context.Context, int64, float64) (BalanceChange, error) {
	return BalanceChange{}, nil
}
func (r *emailVerifyTestUserRepo) SetBalance(context.Context, int64, float64) (BalanceChange, error) {
	return BalanceChange{}, nil
}
func (r *emailVerifyTestUserRepo) UpdateConcurrency(context.Context, int64, int) error { return nil }
func (r *emailVerifyTestUserRepo) BatchSetConcurrency(context.Context, []int64, int) (int, error) {
	return 0, nil
}
func (r *emailVerifyTestUserRepo) BatchAddConcurrency(context.Context, []int64, int) (int, error) {
	return 0, nil
}
func (r *emailVerifyTestUserRepo) BatchUpdateLimits(context.Context, []int64, *int, *int) (int, error) {
	return 0, nil
}
func (r *emailVerifyTestUserRepo) ExistsByEmail(context.Context, string) (bool, error) {
	return false, nil
}
func (r *emailVerifyTestUserRepo) ExistsByEmailAlias(context.Context, string) (bool, error) {
	return false, nil
}
func (r *emailVerifyTestUserRepo) RemoveGroupFromAllowedGroups(context.Context, int64) (int64, error) {
	return 0, nil
}
func (r *emailVerifyTestUserRepo) RemoveGroupFromUserAllowedGroups(context.Context, int64, int64) error {
	return nil
}
func (r *emailVerifyTestUserRepo) AddGroupToAllowedGroups(context.Context, int64, int64) error {
	return nil
}
func (r *emailVerifyTestUserRepo) ListUserAuthIdentities(context.Context, int64) ([]UserAuthIdentityRecord, error) {
	return nil, nil
}
func (r *emailVerifyTestUserRepo) UnbindUserAuthProvider(context.Context, int64, string) error {
	return nil
}
func (r *emailVerifyTestUserRepo) UpdateTotpSecret(context.Context, int64, *string) error { return nil }
func (r *emailVerifyTestUserRepo) EnableTotp(context.Context, int64) error                { return nil }
func (r *emailVerifyTestUserRepo) DisableTotp(context.Context, int64) error               { return nil }
func (r *emailVerifyTestUserRepo) MarkOnboardingTourSeen(context.Context, int64) error {
	return nil
}

type emailVerifyCacheStub struct {
	mu    sync.Mutex
	codes map[string]*VerificationCodeData
}

func newEmailVerifyCacheStub() *emailVerifyCacheStub {
	return &emailVerifyCacheStub{codes: make(map[string]*VerificationCodeData)}
}

func (c *emailVerifyCacheStub) GetVerificationCode(_ context.Context, key string) (*VerificationCodeData, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	d, ok := c.codes[key]
	if !ok {
		return nil, errors.New("not found")
	}
	cp := *d
	return &cp, nil
}

func (c *emailVerifyCacheStub) SetVerificationCode(_ context.Context, key string, data *VerificationCodeData, _ time.Duration) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	cp := *data
	c.codes[key] = &cp
	return nil
}

func (c *emailVerifyCacheStub) DeleteVerificationCode(_ context.Context, key string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.codes, key)
	return nil
}

func (c *emailVerifyCacheStub) IncrVerificationCodeAttempts(_ context.Context, key string) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	d, ok := c.codes[key]
	if !ok {
		return 0, errors.New("not found")
	}
	d.Attempts++
	return d.Attempts, nil
}

func (c *emailVerifyCacheStub) GetNotifyVerifyCode(context.Context, string) (*VerificationCodeData, error) {
	return nil, nil
}
func (c *emailVerifyCacheStub) SetNotifyVerifyCode(context.Context, string, *VerificationCodeData, time.Duration) error {
	return nil
}
func (c *emailVerifyCacheStub) DeleteNotifyVerifyCode(context.Context, string) error { return nil }
func (c *emailVerifyCacheStub) IncrNotifyVerifyCodeAttempts(context.Context, string) (int, error) {
	return 0, nil
}
func (c *emailVerifyCacheStub) GetPasswordResetToken(context.Context, string) (*PasswordResetTokenData, error) {
	return nil, nil
}
func (c *emailVerifyCacheStub) SetPasswordResetToken(context.Context, string, *PasswordResetTokenData, time.Duration) error {
	return nil
}
func (c *emailVerifyCacheStub) DeletePasswordResetToken(context.Context, string) error { return nil }
func (c *emailVerifyCacheStub) ConsumePasswordResetToken(context.Context, string, string) (bool, error) {
	return false, nil
}
func (c *emailVerifyCacheStub) IsPasswordResetEmailInCooldown(context.Context, string) bool {
	return false
}
func (c *emailVerifyCacheStub) SetPasswordResetEmailCooldown(context.Context, string, time.Duration) error {
	return nil
}
func (c *emailVerifyCacheStub) IncrNotifyCodeUserRate(context.Context, int64, time.Duration) (int64, error) {
	return 0, nil
}
func (c *emailVerifyCacheStub) GetNotifyCodeUserRate(context.Context, int64) (int64, error) {
	return 0, nil
}

type emailVerifySettingRepoStub struct {
	values map[string]string
}

func (s *emailVerifySettingRepoStub) Get(ctx context.Context, key string) (*Setting, error) {
	val, err := s.GetValue(ctx, key)
	if err != nil {
		return nil, err
	}
	return &Setting{Key: key, Value: val}, nil
}

func (s *emailVerifySettingRepoStub) GetValue(_ context.Context, key string) (string, error) {
	if v, ok := s.values[key]; ok {
		return v, nil
	}
	return "", ErrSettingNotFound
}
func (s *emailVerifySettingRepoStub) Set(_ context.Context, key, value string) error {
	s.values[key] = value
	return nil
}
func (s *emailVerifySettingRepoStub) GetMultiple(_ context.Context, keys []string) (map[string]string, error) {
	out := make(map[string]string, len(keys))
	for _, k := range keys {
		if v, ok := s.values[k]; ok {
			out[k] = v
		}
	}
	return out, nil
}
func (s *emailVerifySettingRepoStub) SetMultiple(_ context.Context, settings map[string]string) error {
	for k, v := range settings {
		s.values[k] = v
	}
	return nil
}
func (s *emailVerifySettingRepoStub) GetAll(context.Context) (map[string]string, error) {
	return s.values, nil
}
func (s *emailVerifySettingRepoStub) Delete(context.Context, string) error { return nil }

type emailVerifyInvalidatorRecorder struct {
	mu      sync.Mutex
	userIDs []int64
}

func (r *emailVerifyInvalidatorRecorder) InvalidateAuthCacheByKey(context.Context, string) {}
func (r *emailVerifyInvalidatorRecorder) InvalidateAuthCacheByUserID(_ context.Context, userID int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.userIDs = append(r.userIDs, userID)
}
func (r *emailVerifyInvalidatorRecorder) InvalidateAuthCacheByGroupID(context.Context, int64) {}

func (r *emailVerifyInvalidatorRecorder) snapshot() []int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]int64(nil), r.userIDs...)
}

func TestSignAndParseUserEmailVerifyToken(t *testing.T) {
	secret := "0123456789abcdef0123456789abcdef"
	now := time.Date(2026, 12, 16, 6, 0, 0, 0, time.UTC)

	tok, err := SignUserEmailVerifyToken(secret, 42, "  Alice@Acme.COM ", now.Add(72*time.Hour))
	require.NoError(t, err)

	claims, err := ParseUserEmailVerifyToken(secret, tok, now.Add(1*time.Hour))
	require.NoError(t, err)
	require.Equal(t, int64(42), claims.UserID)
	require.Equal(t, "alice@acme.com", claims.Email)
	require.Equal(t, userEmailVerifyTokenPurpose, claims.Purpose)

	// Expired after 72h -> ErrEmailVerifyTokenExpired
	_, err = ParseUserEmailVerifyToken(secret, tok, now.Add(73*time.Hour))
	require.ErrorIs(t, err, ErrEmailVerifyTokenExpired)

	// Tampered signature -> ErrEmailVerifyTokenInvalid
	_, err = ParseUserEmailVerifyToken(secret, tok+"x", now)
	require.ErrorIs(t, err, ErrEmailVerifyTokenInvalid)
}

func TestVerifyUserEmailBySignedToken_UnlocksUserAndInvalidatesCache(t *testing.T) {
	repo := newEmailVerifyTestUserRepo()
	inv := &emailVerifyInvalidatorRecorder{}
	cfg := &config.Config{}
	cfg.JWT.Secret = "0123456789abcdef0123456789abcdef"

	u := &User{
		ID:                        201,
		Email:                     "buyer@enterprise.io",
		Role:                      RoleUser,
		Status:                    StatusActive,
		EmailVerificationRequired: true,
	}
	require.NoError(t, repo.Create(context.Background(), u))
	require.True(t, u.NeedsEmailVerificationGate())

	authSvc := &AuthService{
		userRepo:             repo,
		cfg:                  cfg,
		authCacheInvalidator: inv,
	}

	tok, err := SignUserEmailVerifyToken(cfg.JWT.Secret, u.ID, u.Email, time.Now().UTC().Add(24*time.Hour))
	require.NoError(t, err)

	verifiedUser, err := authSvc.VerifyUserEmailBySignedToken(context.Background(), tok)
	require.NoError(t, err)
	require.True(t, verifiedUser.IsEmailVerified())
	require.False(t, verifiedUser.NeedsEmailVerificationGate())
	require.Equal(t, []int64{201}, inv.snapshot())

	persisted, err := repo.GetByID(context.Background(), u.ID)
	require.NoError(t, err)
	require.NotNil(t, persisted.EmailVerifiedAt)
}

func TestConfirmUserAccountEmailVerificationCode_ReplacesTkPlaceholderAndUnlocks(t *testing.T) {
	repo := newEmailVerifyTestUserRepo()
	cache := newEmailVerifyCacheStub()
	settingRepo := &emailVerifySettingRepoStub{values: map[string]string{}}
	emailSvc := NewEmailService(settingRepo, cache)
	inv := &emailVerifyInvalidatorRecorder{}
	cfg := &config.Config{}
	cfg.JWT.Secret = "0123456789abcdef0123456789abcdef"

	u := &User{
		ID:                        202,
		Email:                     "customer202@tk.com",
		Role:                      RoleUser,
		Status:                    StatusActive,
		EmailVerificationRequired: true,
	}
	require.NoError(t, repo.Create(context.Background(), u))

	authSvc := &AuthService{
		userRepo:             repo,
		cfg:                  cfg,
		emailService:         emailSvc,
		authCacheInvalidator: inv,
	}

	// Sending to @tk.com placeholder without providing real email must fail cleanly
	_, err := authSvc.SendUserAccountEmailVerification(context.Background(), u.ID, "", "https://api.tokenkey.dev", "zh-CN")
	require.ErrorIs(t, err, ErrPlaceholderEmailReplaceRequired)

	// Seed 6-digit OTP for real replacement email and confirm
	realEmail := "founder@realcorp.com"
	cacheKey := userAccountVerifyCodeCacheKey(u.ID, realEmail)
	require.NoError(t, cache.SetVerificationCode(context.Background(), cacheKey, &VerificationCodeData{
		Code:      "654321",
		CreatedAt: time.Now(),
		ExpiresAt: time.Now().Add(15 * time.Minute),
	}, 15*time.Minute))

	updated, err := authSvc.ConfirmUserAccountEmailVerificationCode(context.Background(), u.ID, realEmail, "654321")
	require.NoError(t, err)
	require.Equal(t, realEmail, updated.Email)
	require.True(t, updated.IsEmailVerified())
	require.False(t, updated.NeedsEmailVerificationGate())
	require.Equal(t, []int64{202}, inv.snapshot())
}

func TestAdminUserEmailVerification_CreateSendMarkVerifiedAndDisableGate(t *testing.T) {
	repo := newEmailVerifyTestUserRepo()
	cache := newEmailVerifyCacheStub()
	// SMTP unconfigured so SendUserEmailVerification exercises the graceful save + EmailError path
	settingRepo := &emailVerifySettingRepoStub{values: map[string]string{}}
	emailSvc := NewEmailService(settingRepo, cache)
	inv := &emailVerifyInvalidatorRecorder{}
	cfg := &config.Config{}
	cfg.JWT.Secret = "0123456789abcdef0123456789abcdef"

	adminSvc := &adminServiceImpl{
		cfg:                  cfg,
		userRepo:             repo,
		authCacheInvalidator: inv,
		emailService:         emailSvc,
	}

	// 1. Admin CreateUser with EmailVerificationRequired = true
	created, err := adminSvc.CreateUser(context.Background(), &CreateUserInput{
		Email:                     "newclient@company.com",
		Password:                  "SecretPass123!",
		Role:                      RoleUser,
		Concurrency:               5,
		EmailVerificationRequired: true,
	})
	require.NoError(t, err)
	require.True(t, created.EmailVerificationRequired)
	require.False(t, created.IsEmailVerified())
	require.True(t, created.NeedsEmailVerificationGate())

	// 2. Admin SendUserEmailVerification with new email when SMTP is unconfigured:
	// still updates email + keeps gate required + invalidates cache + reports exact SMTP error
	sendRes, err := adminSvc.SendUserEmailVerification(context.Background(), created.ID, AdminSendUserEmailVerificationInput{
		Email:               "cto@company.com",
		RequireVerification: true,
		RequestOrigin:       "https://api.tokenkey.dev",
		ActorAdminID:        1,
	})
	require.NoError(t, err)
	require.False(t, sendRes.EmailSent)
	require.Contains(t, sendRes.EmailError, "email service not configured")
	require.Equal(t, "cto@company.com", sendRes.User.Email)
	require.True(t, sendRes.User.NeedsEmailVerificationGate())

	// 3. Admin toggle off gate via UpdateUser (先放行使用)
	gateOff := false
	unlocked, err := adminSvc.UpdateUser(context.Background(), created.ID, &UpdateUserInput{
		EmailVerificationRequired: &gateOff,
		ActorAdminID:              1,
	})
	require.NoError(t, err)
	require.False(t, unlocked.EmailVerificationRequired)
	require.False(t, unlocked.NeedsEmailVerificationGate())

	// 4. Re-enable gate and MarkUserEmailVerified (手动标记已验证)
	gateOn := true
	_, err = adminSvc.UpdateUser(context.Background(), created.ID, &UpdateUserInput{
		EmailVerificationRequired: &gateOn,
		ActorAdminID:              1,
	})
	require.NoError(t, err)

	marked, err := adminSvc.MarkUserEmailVerified(context.Background(), created.ID, 1)
	require.NoError(t, err)
	require.True(t, marked.IsEmailVerified())
	require.False(t, marked.NeedsEmailVerificationGate())
	require.NotEmpty(t, inv.snapshot())
}

func TestAPIKeyAuthSnapshot_V31PreservesUserEmailVerificationGate(t *testing.T) {
	svc := &APIKeyService{}
	verifiedAt := time.Date(2026, 12, 16, 6, 45, 0, 0, time.UTC)
	orig := &APIKey{
		ID:     77,
		UserID: 303,
		Key:    "sk-v31-snapshot",
		Status: StatusActive,
		User: &User{
			ID:                        303,
			Email:                     "snap@acme.com",
			Role:                      RoleUser,
			Status:                    StatusActive,
			EmailVerificationRequired: true,
			EmailVerifiedAt:           &verifiedAt,
		},
	}

	snap := svc.snapshotFromAPIKey(context.Background(), orig)
	require.NotNil(t, snap)
	require.Equal(t, apiKeyAuthSnapshotVersion, snap.Version)

	hydrated, used, err := svc.applyAuthCacheEntry(orig.Key, &APIKeyAuthCacheEntry{Snapshot: snap})
	require.NoError(t, err)
	require.True(t, used)
	require.True(t, hydrated.User.EmailVerificationRequired)
	require.NotNil(t, hydrated.User.EmailVerifiedAt)
	require.True(t, hydrated.User.EmailVerifiedAt.Equal(verifiedAt))

	// Old v30 cache entry must miss so live nodes rebuild with email verification fields
	snap.Version = 30
	_, usedOld, err := svc.applyAuthCacheEntry(orig.Key, &APIKeyAuthCacheEntry{Snapshot: snap})
	require.NoError(t, err)
	require.False(t, usedOld)
}
