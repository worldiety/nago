// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package ollama

import (
	"github.com/worldiety/enum"
	"github.com/worldiety/i18n"
	"go.wdy.de/nago/application/ai/provider"
	"go.wdy.de/nago/application/secret"
	"golang.org/x/text/language"
)

// The rename is part of the persisted secret format and must never change, otherwise stored secrets can no longer be
// decoded. It keeps the name of the OpenAI-compatible provider, which this package was before it became the Ollama
// provider.
var _ = enum.Variant[secret.Credentials, Settings](
	enum.Rename[Settings]("nago.ai.openai.settings"),
)

// Register wires this provider's factory into the global provider registry, so it becomes available only when
// the host application side-imports this package.
var _ = registerProvider()

func registerProvider() any {
	provider.Register[Settings](NewProvider)
	return nil
}

var (
	StrOllamaSettingsTitle         = i18n.MustString("nago.ai.ollama.settings_title", i18n.Values{language.English: "My Ollama server", language.German: "Mein Ollama-Server"})
	StrOllamaSettingsName          = i18n.MustString("nago.ai.ollama.settings_name", i18n.Values{language.English: "Ollama", language.German: "Ollama"})
	StrOllamaSettingsDescription   = i18n.MustString("nago.ai.ollama.settings_desc", i18n.Values{language.English: "Connect a local Ollama server or Ollama Cloud through its OpenAI-compatible Chat Completions API. Vision models read images, other attachments are refused.", language.German: "Anbindung eines lokalen Ollama-Servers oder von Ollama Cloud über die OpenAI-kompatible Chat Completions API. Vision-Modelle lesen Bilder, andere Anhänge werden abgelehnt."})
	StrOllamaSettingsToken         = i18n.MustString("nago.ai.ollama.settings_token", i18n.Values{language.English: "API Token", language.German: "API Token"})
	StrOllamaSettingsTokenDesc     = i18n.MustString("nago.ai.ollama.settings_token_desc", i18n.Values{language.English: "Sent as Bearer token, e.g. the API key of Ollama Cloud. A local server needs none, then leave it empty.", language.German: "Wird als Bearer-Token gesendet, z.B. der API-Schlüssel von Ollama Cloud. Ein lokaler Server braucht keinen, dann das Feld leer lassen."})
	StrOllamaSettingsBaseURL       = i18n.MustString("nago.ai.ollama.settings_base_url", i18n.Values{language.English: "Base URL", language.German: "Basis-URL"})
	StrOllamaSettingsBaseURLDesc   = i18n.MustString("nago.ai.ollama.settings_base_url_desc", i18n.Values{language.English: "Endpoint of the API including the version path, e.g. https://ollama.com/v1 for Ollama Cloud. Leave empty for a local server at http://localhost:11434/v1.", language.German: "Endpunkt der API inklusive Versionspfad, z.B. https://ollama.com/v1 für Ollama Cloud. Leer lassen für einen lokalen Server unter http://localhost:11434/v1."})
	StrOllamaSettingsMaxTokens     = i18n.MustString("nago.ai.ollama.settings_max_tokens", i18n.Values{language.English: "Default max. output tokens", language.German: "Standard max. Ausgabe-Tokens"})
	StrOllamaSettingsMaxTokensDesc = i18n.MustString("nago.ai.ollama.settings_max_tokens_desc", i18n.Values{language.English: "Used when a request does not set a limit itself. 0 = let the server decide.", language.German: "Wird verwendet, wenn eine Anfrage selbst kein Limit setzt. 0 = der Server entscheidet."})
	StrOllamaSettingsRPS           = i18n.MustString("nago.ai.ollama.settings_rps", i18n.Values{language.English: "Requests per Second", language.German: "Anfragen pro Sekunde"})
	StrOllamaSettingsRPSDesc       = i18n.MustString("nago.ai.ollama.settings_rps_desc", i18n.Values{language.English: "Limit the rate of requests against the API", language.German: "Anfragebegrenzung pro Sekunde an die API."})
)

// Settings configures the Ollama provider. It speaks the stateless, OpenAI-compatible Chat Completions API of a
// local Ollama server or of Ollama Cloud, and asks the native API of the same server, which models read images.
//
// The Name and Token fields intentionally keep their historic (untagged) JSON names, so secrets stored by earlier
// versions of this package decode unchanged.
type Settings struct {
	Name        string `value:"nago.ai.ollama.settings_title"`
	Description string `label:"nago.common.label.description" lines:"3"`
	// Token is the API key sent as Bearer token. Optional, because local servers usually do not require one.
	Token string `label:"nago.ai.ollama.settings_token" supportingText:"nago.ai.ollama.settings_token_desc" style:"secret" credentialWriteOnly:"true"`
	// BaseURL is the API endpoint including the version path. Empty means [DefaultBaseURL].
	BaseURL string `label:"nago.ai.ollama.settings_base_url" supportingText:"nago.ai.ollama.settings_base_url_desc" json:"baseUrl" credentialAddress:"true"`
	// MaxTokens is the output token limit used when [completion.Options.MaxTokens] is not set. Zero omits the
	// limit, so the server default applies.
	MaxTokens int      `label:"nago.ai.ollama.settings_max_tokens" supportingText:"nago.ai.ollama.settings_max_tokens_desc" json:"maxTokens"`
	RPS       int      `label:"nago.ai.ollama.settings_rps" supportingText:"nago.ai.ollama.settings_rps_desc" json:"rps"`
	Debug     bool     `json:"debug"`
	_         struct{} `credentialName:"nago.ai.ollama.settings_name" credentialDescription:"nago.ai.ollama.settings_desc" credentialLogo:"https://ollama.com/public/ollama.png"`
}

func (Settings) Credentials() bool {
	return true
}

func (s Settings) GetName() string {
	return s.Name
}

func (s Settings) IsZero() bool {
	return s == Settings{}
}
