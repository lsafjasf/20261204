package mockprovider

import (
	"example.com/modelbudget/internal/tokenizer"
)

// TokenSample is a locally generated token-count fixture. It is never fetched
// from a vendor API.
type TokenSample struct {
	ID               string          `json:"id"`
	Model            string          `json:"model"`
	Provider         string          `json:"provider"`
	Text             string          `json:"text"`
	TokenizerID      string          `json:"tokenizer_id"`
	TokenizerVersion string          `json:"tokenizer_version"`
	Count            tokenizer.Count `json:"count"`
	Source           string          `json:"source"`
}

var sampleInputs = []struct {
	id   string
	text string
}{
	{"ascii", "Explain context windows in one useful sentence."},
	{"mixed-cjk", "模型接入层需要在北京时间下稳定计算预算。"},
	{"code", "func budget(input int, window int) bool { return input < window }"},
	{"emoji", "Deploy status: 🚀 ✅ 🔒"},
}

// Samples produces deterministic token-count samples for every model using its
// actual provider tokenizer. The local mock owns the fixture generation.
func (p *Provider) Samples() ([]TokenSample, error) {
	infos := p.registry.Models()
	out := make([]TokenSample, 0, len(infos)*len(sampleInputs))
	for _, info := range infos {
		_, tok, err := p.registry.Resolve(info.ID)
		if err != nil {
			return nil, err
		}
		for _, input := range sampleInputs {
			out = append(out, TokenSample{
				ID:               info.ID + "/" + input.id,
				Model:            info.ID,
				Provider:         info.Provider,
				Text:             input.text,
				TokenizerID:      tok.ID(),
				TokenizerVersion: tok.Version(),
				Count:            tok.Count(input.text),
				Source:           "mockprovider:local",
			})
		}
	}
	return out, nil
}
