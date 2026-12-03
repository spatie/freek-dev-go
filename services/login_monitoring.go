package services

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"math/big"
	"strconv"
	"strings"
	"time"

	health "github.com/spatie/laravel-health-go"
	suspiciouslogin "github.com/spatie/laravel-suspicious-login-go"
	laravel "go.laravel.com"
	"go.laravel.com/date"
	"go.laravel.com/db"
)

type LoginMonitoringPackage struct{}

func (LoginMonitoringPackage) Register(app *laravel.Registrar) error {
	return suspiciouslogin.New(func(c *suspiciouslogin.Config) {
		c.Enabled = app.Env().Bool("BLOG_LOGIN_MONITORING", false) && !app.Env().Bool("BLOG_READONLY", true)
		c.Preset = suspiciouslogin.MonitorOnlyPreset()
		c.Geolocation = suspiciouslogin.NullGeolocation{}
		c.Reputation = suspiciouslogin.NullReputation{}
		c.Store = LoginHistory{}
	}).Register(app)
}

type LoginHistory struct{}

func (LoginHistory) Save(ctx context.Context, attempt *suspiciouslogin.LoginAttempt) error {
	if !From(ctx).LoginMonitoring || From(ctx).ReadOnly {
		return fmt.Errorf("login monitoring writes are disabled")
	}
	if attempt.ID == 0 {
		id, err := rand.Int(rand.Reader, big.NewInt(1<<62))
		if err != nil {
			return err
		}
		attempt.ID = id.Int64() + 1
	}
	if !strings.HasPrefix(attempt.UserType, "go-blog:") {
		attempt.UserType = "go-blog:" + attempt.UserType
	}
	agent := []rune(attempt.UserAgent)
	if len(agent) > 1024 {
		attempt.UserAgent = string(agent[:1024])
	}
	level := any(nil)
	if attempt.RiskLevel != nil {
		level = map[suspiciouslogin.RiskLevel]string{suspiciouslogin.Low: "Low", suspiciouslogin.Medium: "Medium", suspiciouslogin.High: "High"}[*attempt.RiskLevel]
	}
	reasons := []suspiciouslogin.Reason{}
	if attempt.Reasons != nil {
		reasons = attempt.Reasons.V
	}
	properties := map[string]any{}
	if attempt.Properties != nil {
		properties = attempt.Properties.V
	}
	id := "go-blog:" + strconv.FormatInt(attempt.ID, 10)
	data, err := json.Marshal(map[string]any{
		"id": id, "user_type": attempt.UserType, "user_id": attempt.UserID, "identifier": attempt.Identifier,
		"guard": attempt.Guard, "successful": attempt.Successful, "blocked": attempt.Blocked,
		"context":  map[string]any{"ip": attempt.IPAddress, "user_agent": attempt.UserAgent, "device_fingerprint": attempt.DeviceFingerprint},
		"location": nil, "risk_score": attempt.RiskScore, "risk_level": level, "reasons": reasons, "properties": properties,
		"created_at": attempt.CreatedAt.Unix(), "go_attempt": attempt,
	})
	if err != nil {
		return err
	}
	_, err = db.Table("suspicious_login_attempts").Upsert(ctx, []db.Values{{
		"id": id, "user_type": attempt.UserType, "user_id": attempt.UserID, "identifier": attempt.Identifier,
		"successful": attempt.Successful, "blocked": attempt.Blocked, "observed_at": attempt.CreatedAt.Unix(), "data": string(data),
	}}, []string{"id"}, nil)
	return err
}

func (LoginHistory) Find(ctx context.Context, id int64) (suspiciouslogin.LoginAttempt, error) {
	row, err := loginRows().WhereEq("id", "go-blog:"+strconv.FormatInt(id, 10)).First[loginRow](ctx)
	if err != nil {
		return suspiciouslogin.LoginAttempt{}, err
	}
	return row.attempt()
}

func (LoginHistory) History(ctx context.Context, a *suspiciouslogin.LoginAttempt) ([]suspiciouslogin.LoginAttempt, error) {
	return readLoginRows(ctx, loginRows().WhereEq("user_type", a.UserType).WhereEq("user_id", a.UserID).
		WhereNe("id", "go-blog:"+strconv.FormatInt(a.ID, 10)).Where("observed_at", "<=", a.CreatedAt.Unix()))
}

func (LoginHistory) Failures(ctx context.Context, a *suspiciouslogin.LoginAttempt, window time.Duration) ([]suspiciouslogin.LoginAttempt, error) {
	attempts, err := readLoginRows(ctx, loginRows().WhereEq("successful", false).
		Where("observed_at", ">=", a.CreatedAt.Add(-window).Unix()).Where("observed_at", "<=", a.CreatedAt.Unix()).
		WhereNe("id", "go-blog:"+strconv.FormatInt(a.ID, 10)))
	if err != nil {
		return nil, err
	}
	result := []suspiciouslogin.LoginAttempt{}
	for _, attempt := range attempts {
		if attempt.IPAddress == a.IPAddress {
			result = append(result, attempt)
		}
	}
	return result, nil
}

func (LoginHistory) Prune(ctx context.Context, before time.Time) (int64, error) {
	if !From(ctx).LoginMonitoring || From(ctx).ReadOnly {
		return 0, fmt.Errorf("login monitoring writes are disabled")
	}
	return loginRows().Where("observed_at", "<=", before.Unix()).Delete(ctx)
}

func loginRows() *db.Query {
	return db.Table("suspicious_login_attempts").Where("id", "LIKE", "go-blog:%")
}

type loginRow struct {
	Data    string
	Blocked bool
}

func (r loginRow) attempt() (suspiciouslogin.LoginAttempt, error) {
	var data struct {
		Attempt suspiciouslogin.LoginAttempt `json:"go_attempt"`
	}
	if err := json.Unmarshal([]byte(r.Data), &data); err != nil {
		return data.Attempt, err
	}
	if data.Attempt.ID == 0 {
		return data.Attempt, fmt.Errorf("Go login history record has no attempt")
	}
	data.Attempt.Blocked = r.Blocked
	return data.Attempt, nil
}

func readLoginRows(ctx context.Context, query *db.Query) ([]suspiciouslogin.LoginAttempt, error) {
	rows, err := query.OrderByDesc("observed_at").OrderByDesc("id").Get[loginRow](ctx)
	if err != nil {
		return nil, err
	}
	attempts := make([]suspiciouslogin.LoginAttempt, 0, len(rows))
	for _, row := range rows {
		attempt, err := row.attempt()
		if err != nil {
			return nil, err
		}
		attempts = append(attempts, attempt)
	}
	return attempts, nil
}

type SuspiciousLoginCheck struct{}

func (SuspiciousLoginCheck) Run(ctx context.Context) (health.Result, error) {
	if !From(ctx).LoginMonitoring {
		return health.Result{Status: health.Skipped, ShortSummary: "Login monitoring is disabled"}, nil
	}
	attempts, err := readLoginRows(ctx, loginRows().Where("observed_at", ">=", date.Now(ctx).Add(-24*time.Hour).Unix()).Where("observed_at", "<=", date.Now(ctx).Unix()))
	if err != nil {
		return health.Result{}, err
	}
	medium, high := 0, 0
	for _, attempt := range attempts {
		if attempt.RiskLevel == nil {
			continue
		}
		switch *attempt.RiskLevel {
		case suspiciouslogin.Medium:
			medium++
		case suspiciouslogin.High:
			high++
		}
	}
	result := health.Result{Status: health.OK, ShortSummary: fmt.Sprintf("%d medium, %d high risk logins in 24 hours", medium, high), Meta: map[string]any{"medium": medium, "high": high}}
	if medium > 0 {
		result.Status = health.Warning
	}
	if high > 0 {
		result.Status = health.Failed
	}
	return result, nil
}
