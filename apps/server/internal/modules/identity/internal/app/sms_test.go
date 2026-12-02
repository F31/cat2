package app

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"testing"
	"time"

	"catcube/internal/modules/identity/internal/domain"
	"catcube/internal/modules/identity/internal/infra"
	"catcube/internal/ports"
)

// fakeRepo 只实现短信链路用到的方法；其余方法由内嵌接口兜底（未被调用）。
type fakeRepo struct {
	Repo
	recentSent bool
	phoneN     int
	ipN        int

	createdMsgID int64
	createdCode  []byte
	createdPhone []byte
	createdScene string
	createdIP    string

	marked    []markCall
	refreshed [][]byte
	due       []infra.SMSMessage
}

type markCall struct {
	ID          int64
	Status      int16
	ProviderMsg string
	ErrCode     string
	NextRetry   time.Time
}

func (f *fakeRepo) RecentSMSSent(context.Context, []byte, string, time.Duration) (time.Time, bool, error) {
	return time.Time{}, f.recentSent, nil
}
func (f *fakeRepo) CountSMSToday(context.Context, []byte, string) (int, int, error) {
	return f.phoneN, f.ipN, nil
}
func (f *fakeRepo) CreateSMSCodeAndMessage(_ context.Context, hmac, codeHash, phoneEnc []byte,
	_ time.Duration, scene, _ string, ip string) (int64, error) {
	f.createdMsgID = 100
	f.createdCode = codeHash
	f.createdPhone = phoneEnc
	f.createdScene = scene
	f.createdIP = ip
	return f.createdMsgID, nil
}
func (f *fakeRepo) MarkSMSResult(_ context.Context, id int64, status int16, providerMsg, errCode string, nextRetry time.Time) error {
	f.marked = append(f.marked, markCall{ID: id, Status: status, ProviderMsg: providerMsg, ErrCode: errCode, NextRetry: nextRetry})
	return nil
}
func (f *fakeRepo) RefreshSMSCode(_ context.Context, _ []byte, codeHash []byte, _ string, _ time.Duration) error {
	f.refreshed = append(f.refreshed, codeHash)
	return nil
}

// UserByID 供"发码给本人"链路使用（step_up / reset 场景）。
func (f *fakeRepo) UserByID(context.Context, int64) (infra.User, error) {
	return infra.User{ID: 7, PhoneHMAC: []byte("hmac-7"), PhoneEnc: []byte("13800138000")}, nil
}
func (f *fakeRepo) ListDueSMS(context.Context, int) ([]infra.SMSMessage, error) {
	return f.due, nil
}

// fakeSMS 记录发送调用；可指定返回错误。
type fakeSMS struct {
	sent []ports.SMSCode
	err  error
}

func (f *fakeSMS) SendCode(_ context.Context, msg ports.SMSCode) (string, error) {
	f.sent = append(f.sent, msg)
	if f.err != nil {
		return "", f.err
	}
	return "serial-1", nil
}

// fakeSettings 业务配置（短信模板/参数/限额）。
type fakeSettings map[string]string

func (f fakeSettings) Get(_ context.Context, _ int16, key string) (string, error) {
	if v, ok := f[key]; ok {
		return v, nil
	}
	return "", fmt.Errorf("settings: 未登记的配置键 %q", key)
}

func (f fakeSettings) Int(ctx context.Context, spaceID int16, key string) (int64, error) {
	v, err := f.Get(ctx, spaceID, key)
	if err != nil {
		return 0, err
	}
	return strconv.ParseInt(v, 10, 64)
}

func testSMSSettings(phoneLimit, ipLimit int) fakeSettings {
	return fakeSettings{
		"sms.template.login":    "tpl-login",
		"sms.template.params":   "code,ttl",
		"sms.daily_limit.phone": strconv.Itoa(phoneLimit),
		"sms.daily_limit.ip":    strconv.Itoa(ipLimit),
	}
}

func newTestService(r Repo, sms ports.SMS, settings SettingsReader) *Service {
	return NewService(Options{
		Repo: r, SMS: sms, Settings: settings,
		BlindKey: []byte("test-blind-key"),
	})
}

func TestRequestSMSCodeSendsAndMarksAccepted(t *testing.T) {
	repo := &fakeRepo{}
	smsPort := &fakeSMS{}
	svc := newTestService(repo, smsPort, testSMSSettings(10, 20))

	if err := svc.RequestSMSCode(context.Background(), "13800138000", "1.2.3.4"); err != nil {
		t.Fatalf("RequestSMSCode: %v", err)
	}
	if len(smsPort.sent) != 1 {
		t.Fatalf("应发送 1 条，实际 %d", len(smsPort.sent))
	}
	msg := smsPort.sent[0]
	if msg.Phone != "13800138000" || msg.TemplateID != "tpl-login" || msg.Scene != "login" {
		t.Fatalf("发送内容不符: %+v", msg)
	}
	if len(msg.Params) != 2 || len(msg.Params[0]) != 6 || msg.Params[1] != "5" {
		t.Fatalf("模板参数应与 code,ttl 对应: %+v", msg.Params)
	}
	if len(repo.marked) != 1 || repo.marked[0].Status != domain.SMSStatusAccepted {
		t.Fatalf("应回写已受理: %+v", repo.marked)
	}
	if repo.marked[0].ProviderMsg != "serial-1" {
		t.Fatalf("应记录供应商流水号: %+v", repo.marked[0])
	}
	if repo.createdScene != "login" || repo.createdIP != "1.2.3.4" {
		t.Fatalf("台账场景/IP 不符: %+v", repo)
	}
	if len(repo.createdPhone) == 0 {
		t.Fatal("台账应保存手机号密文（补偿重发用）")
	}
}

func TestRequestSMSCodeDedupWithinWindow(t *testing.T) {
	repo := &fakeRepo{recentSent: true}
	smsPort := &fakeSMS{}
	svc := newTestService(repo, smsPort, testSMSSettings(10, 20))

	err := svc.RequestSMSCode(context.Background(), "13800138000", "")
	if !errors.Is(err, domain.ErrSMSTooFrequent) {
		t.Fatalf("err = %v, 期望 ErrSMSTooFrequent", err)
	}
	if len(smsPort.sent) != 0 {
		t.Fatal("去重命中时不应再发送")
	}
}

func TestRequestSMSCodeDailyQuota(t *testing.T) {
	repo := &fakeRepo{phoneN: 10}
	svc := newTestService(repo, &fakeSMS{}, testSMSSettings(10, 20))
	if err := svc.RequestSMSCode(context.Background(), "13800138000", ""); !errors.Is(err, domain.ErrSMSQuotaExceeded) {
		t.Fatalf("err = %v, 期望 ErrSMSQuotaExceeded", err)
	}

	repo2 := &fakeRepo{ipN: 20}
	svc2 := newTestService(repo2, &fakeSMS{}, testSMSSettings(10, 20))
	if err := svc2.RequestSMSCode(context.Background(), "13800138000", ""); !errors.Is(err, domain.ErrSMSQuotaExceeded) {
		t.Fatalf("IP 限额 err = %v, 期望 ErrSMSQuotaExceeded", err)
	}
}

func TestRequestSMSCodeRetryableFailureSchedulesRetry(t *testing.T) {
	repo := &fakeRepo{}
	smsPort := &fakeSMS{err: &ports.SMSError{Code: "RequestLimitExceeded", Retryable: true}}
	svc := newTestService(repo, smsPort, testSMSSettings(10, 20))

	err := svc.RequestSMSCode(context.Background(), "13800138000", "")
	if !errors.Is(err, domain.ErrSMSUpstream) {
		t.Fatalf("err = %v, 期望 ErrSMSUpstream", err)
	}
	if len(repo.marked) != 1 || repo.marked[0].Status != domain.SMSStatusRetrying {
		t.Fatalf("可重试失败应置待重试: %+v", repo.marked)
	}
	if !repo.marked[0].NextRetry.After(time.Now()) {
		t.Fatalf("待重试应带下次重试时间: %+v", repo.marked[0])
	}
}

func TestRequestSMSCodeBusinessFailureGoesDead(t *testing.T) {
	repo := &fakeRepo{}
	smsPort := &fakeSMS{err: &ports.SMSError{Code: "FailedOperation.TemplateParamSetNotMatchApprovedTemplate"}}
	svc := newTestService(repo, smsPort, testSMSSettings(10, 20))

	_ = svc.RequestSMSCode(context.Background(), "13800138000", "")
	if len(repo.marked) != 1 || repo.marked[0].Status != domain.SMSStatusDead {
		t.Fatalf("业务错误应直接死信: %+v", repo.marked)
	}
}

func TestDispatchDueSMSRetriesWithFreshCode(t *testing.T) {
	repo := &fakeRepo{due: []infra.SMSMessage{{
		ID: 7, PhoneEnc: []byte("13800138000"), Scene: "login", TemplateID: "tpl-login", Attempts: 1,
	}}}
	smsPort := &fakeSMS{}
	svc := newTestService(repo, smsPort, testSMSSettings(10, 20))

	if err := svc.DispatchDueSMS(context.Background()); err != nil {
		t.Fatalf("DispatchDueSMS: %v", err)
	}
	if len(repo.refreshed) != 1 {
		t.Fatalf("重发前应轮换验证码，实际 %d", len(repo.refreshed))
	}
	if len(smsPort.sent) != 1 || smsPort.sent[0].Phone != "13800138000" {
		t.Fatalf("应重发到解密后的手机号: %+v", smsPort.sent)
	}
	if len(repo.marked) != 1 || repo.marked[0].Status != domain.SMSStatusAccepted {
		t.Fatalf("重发成功应置已受理: %+v", repo.marked)
	}
}

func TestDispatchSkipsInDevMode(t *testing.T) {
	repo := &fakeRepo{}
	smsPort := &fakeSMS{}
	svc := NewService(Options{Repo: repo, SMS: smsPort, DevSMSCode: "123456", BlindKey: []byte("k")})
	if err := svc.DispatchDueSMS(context.Background()); err != nil {
		t.Fatalf("DispatchDueSMS: %v", err)
	}
	if len(smsPort.sent) != 0 {
		t.Fatal("开发态固定验证码不应调用短信通道")
	}
}

func TestRequestSMSCodeDisabledProviderIsNotAlerted(t *testing.T) {
	repo := &fakeRepo{}
	smsPort := &fakeSMS{err: &ports.SMSError{Code: "sms_disabled", Message: "短信通道未开通"}}
	svc := newTestService(repo, smsPort, testSMSSettings(10, 20))

	err := svc.RequestSMSCode(context.Background(), "13800138000", "")
	if !errors.Is(err, domain.ErrSMSUpstream) {
		t.Fatalf("err = %v, 期望 ErrSMSUpstream", err)
	}
	if len(repo.marked) != 1 || repo.marked[0].Status != domain.SMSStatusDead {
		t.Fatalf("通道未开通应静默置死信（不告警）: %+v", repo.marked)
	}
	if repo.marked[0].ErrCode != "sms_disabled" {
		t.Fatalf("应记录错误码 sms_disabled: %+v", repo.marked[0])
	}
}

func TestSendTestSMS(t *testing.T) {
	repo := &fakeRepo{}
	smsPort := &fakeSMS{}
	svc := newTestService(repo, smsPort, testSMSSettings(10, 20))

	res, err := svc.SendTestSMS(context.Background(), "13800138000")
	if err != nil || !res.Sent || res.ProviderID != "serial-1" || res.TemplateID != "tpl-login" {
		t.Fatalf("测试发送失败: %+v %v", res, err)
	}
	if len(smsPort.sent) != 1 || len(smsPort.sent[0].Params) != 2 {
		t.Fatalf("应按模板参数发送: %+v", smsPort.sent)
	}
	if len(repo.marked) != 0 {
		t.Fatal("测试发送不应写发送台账")
	}
	if _, err := svc.SendTestSMS(context.Background(), "123"); !errors.Is(err, domain.ErrPhoneRequired) {
		t.Fatalf("非法手机号应报错: %v", err)
	}
}

func TestSMSRetryDelayBackoff(t *testing.T) {
	if got := domain.SMSRetryDelay(1); got != 5*time.Second {
		t.Fatalf("第 1 次退避 = %v", got)
	}
	if got := domain.SMSRetryDelay(2); got != 15*time.Second {
		t.Fatalf("第 2 次退避 = %v", got)
	}
	if got := domain.SMSRetryDelay(3); got != 45*time.Second {
		t.Fatalf("第 3 次退避 = %v", got)
	}
}

// TestSMSCodeScenesAreDistinct 二次验证码与找回密码码必须使用不同场景，
// 否则登录验证码可以直接拿去重置密码（P0-6）。
func TestSMSCodeScenesAreDistinct(t *testing.T) {
	ctx := context.Background()

	repoStepUp := &fakeRepo{}
	smsStepUp := &fakeSMS{}
	svc := newTestService(repoStepUp, smsStepUp, testSMSSettings(10, 20))
	if err := svc.SendStepUpCode(ctx, 7); err != nil {
		t.Fatalf("SendStepUpCode: %v", err)
	}
	if repoStepUp.createdScene != SceneStepUp {
		t.Fatalf("二次验证码场景 = %q，期望 %q", repoStepUp.createdScene, SceneStepUp)
	}

	repoReset := &fakeRepo{}
	smsReset := &fakeSMS{}
	svc2 := newTestService(repoReset, smsReset, testSMSSettings(10, 20))
	if err := svc2.SendPasswordResetCode(ctx, 7); err != nil {
		t.Fatalf("SendPasswordResetCode: %v", err)
	}
	if repoReset.createdScene != SceneReset {
		t.Fatalf("找回密码码场景 = %q，期望 %q", repoReset.createdScene, SceneReset)
	}

	if SceneLogin == SceneStepUp || SceneLogin == SceneReset || SceneStepUp == SceneReset {
		t.Fatal("三个场景标识必须互不相同")
	}
}
