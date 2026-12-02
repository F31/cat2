package db

import (
	"testing"
	"time"
)

const testDSN = "postgres://catcube:catcube@127.0.0.1:5432/catcube?sslmode=disable"

func TestBuildConfigDefaults(t *testing.T) {
	cfg, err := buildConfig(testDSN, nil)
	if err != nil {
		t.Fatal(err)
	}
	// 未显式配置时不覆盖 pgx 默认，也不注入超时参数
	if _, ok := cfg.ConnConfig.RuntimeParams["statement_timeout"]; ok {
		t.Fatal("未配置时不应注入 statement_timeout")
	}
}

func TestBuildConfigAppliesOptions(t *testing.T) {
	cfg, err := buildConfig(testDSN, []Option{
		WithPoolSize(50, 10),
		WithConnLifetime(30*time.Minute, 5*time.Minute),
		WithStatementTimeout(3 * time.Second),
		WithIdleTxTimeout(10 * time.Second),
		WithLockTimeout(2 * time.Second),
	})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.MaxConns != 50 || cfg.MinConns != 10 {
		t.Fatalf("连接池参数未生效: max=%d min=%d", cfg.MaxConns, cfg.MinConns)
	}
	if cfg.MaxConnLifetime != 30*time.Minute || cfg.MaxConnIdleTime != 5*time.Minute {
		t.Fatalf("连接生命周期未生效: %v %v", cfg.MaxConnLifetime, cfg.MaxConnIdleTime)
	}
	want := map[string]string{
		"statement_timeout":                   "3000",
		"idle_in_transaction_session_timeout": "10000",
		"lock_timeout":                        "2000",
	}
	for k, v := range want {
		if got := cfg.ConnConfig.RuntimeParams[k]; got != v {
			t.Fatalf("%s = %q，期望 %q", k, got, v)
		}
	}
}

func TestBuildConfigRejectsBadDSN(t *testing.T) {
	if _, err := buildConfig("not-a-dsn", nil); err == nil {
		t.Fatal("非法 DSN 应报错")
	}
}
