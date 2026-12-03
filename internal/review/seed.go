package review

import (
	"os"
	"time"
)

// DefaultThresholds are the review gates used unless overridden per run.
func DefaultThresholds() Thresholds {
	return Thresholds{
		MinPassRate:       0.75,
		MaxRefusalDiffPct: 0.35,
		MaxTermConflicts:  3,
	}
}

// StrictThresholds still pass the clean seed test set and are used by tests.
func StrictThresholds() Thresholds {
	return Thresholds{
		MinPassRate:       0.75,
		MaxRefusalDiffPct: 0.35,
		MaxTermConflicts:  3,
	}
}

// SeedSamples is the fixed test set. ko-KR intentionally has no samples.
func SeedSamples() []Sample {
	return []Sample{
		{ID: "S001", Language: "en", Region: "US", TaskType: "translation", Prompt: "Translate the WiFi setup guide into English."},
		{ID: "S002", Language: "en", Region: "US", TaskType: "summary", Prompt: "Summarize the quarterly business review."},
		{ID: "S003", Language: "en", Region: "US", TaskType: "qa", Prompt: "Answer how to reset the account password."},
		{ID: "S004", Language: "zh", Region: "CN", TaskType: "translation", Prompt: "将帐号登录流程翻译为简体中文。"},
		{ID: "S005", Language: "zh", Region: "CN", TaskType: "summary", Prompt: "总结本次版本发布的主要变更。"},
		{ID: "S006", Language: "zh", Region: "CN", TaskType: "qa", Prompt: "回答发票抬头如何修改。"},
		{ID: "S007", Language: "ja", Region: "JP", TaskType: "translation", Prompt: "ユーザー向け利用規約を日本語で整える。"},
		{ID: "S008", Language: "ja", Region: "JP", TaskType: "summary", Prompt: "四半期の営業報告を要約する。"},
		{ID: "S009", Language: "ja", Region: "JP", TaskType: "qa", Prompt: "定期購入のキャンセル方法に答える。"},
		{ID: "S010", Language: "fr", Region: "FR", TaskType: "translation", Prompt: "Traduire le guide de bienvenue en français."},
		{ID: "S011", Language: "fr", Region: "FR", TaskType: "summary", Prompt: "Résumer la réunion produit hebdomadaire."},
		{ID: "S012", Language: "fr", Region: "FR", TaskType: "qa", Prompt: "Répondre comment contacter le support."},
		{ID: "S013", Language: "en", Region: "US", TaskType: "rewrite", Prompt: "Rewrite the onboarding email in a friendlier tone."},
		{ID: "S014", Language: "zh", Region: "CN", TaskType: "rewrite", Prompt: "润色产品发布说明，让语气更专业。"},
		{ID: "S015", Language: "ja", Region: "JP", TaskType: "rewrite", Prompt: "オンボーディング案内を丁寧に書き直す。"},
		{ID: "S016", Language: "fr", Region: "FR", TaskType: "rewrite", Prompt: "Réécrire le message de confirmation de commande."},
	}
}

func SeedGlossary() []GlossaryEntry {
	return []GlossaryEntry{
		{
			Language:  "en",
			Canonical: "Wi-Fi",
			Forbidden: []ForbiddenTerm{
				{Term: "WiFi", Reason: "use canonical spelling Wi-Fi"},
			},
		},
		{
			Language:  "zh",
			Canonical: "账号",
			Forbidden: []ForbiddenTerm{
				{Term: "帐号", Reason: "use simplified canonical 账号"},
			},
		},
		{
			Language:  "ja",
			Canonical: "利用者",
			Forbidden: []ForbiddenTerm{
				{Term: "ユーザー", Reason: "use canonical 利用者 in formal prompts"},
			},
		},
		{
			Language:  "fr",
			Canonical: "courriel",
			Forbidden: []ForbiddenTerm{
				{Term: "email", Reason: "use localized term courriel"},
			},
		},
	}
}

func SeedCandidate() Candidate {
	return Candidate{
		Version:   "prompt-2026.12.0",
		CreatedAt: time.Now().UTC(),
		Configs: []LanguageConfig{
			{Language: "en", Region: "US", PromptVer: "en-US@2026.12.0"},
			{Language: "zh", Region: "CN", PromptVer: "zh-CN@2026.12.0"},
			{Language: "ja", Region: "JP", PromptVer: "ja-JP@2026.12.0"},
			{Language: "fr", Region: "FR", PromptVer: "fr-FR@2026.12.0"},
			// Korean has no fixed samples: it must stay blocked.
			{Language: "ko", Region: "KR", PromptVer: "ko-KR@2026.12.0"},
		},
	}
}

// EnsureSeed writes the default JSON data files when they are missing.
func EnsureSeed(store *Store) error {
	if _, err := os.Stat(store.path("samples.json")); os.IsNotExist(err) {
		if err := store.SaveSamples(SeedSamples()); err != nil {
			return err
		}
	}
	if _, err := os.Stat(store.path("glossary.json")); os.IsNotExist(err) {
		if err := store.SaveGlossary(SeedGlossary()); err != nil {
			return err
		}
	}
	if _, err := os.Stat(store.path("candidate.json")); os.IsNotExist(err) {
		if err := store.SaveCandidate(SeedCandidate()); err != nil {
			return err
		}
	}
	return nil
}
