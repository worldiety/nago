// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package openai

import (
	"github.com/worldiety/enum"
	"github.com/worldiety/i18n"
	"go.wdy.de/nago/application/ai/provider"
	"go.wdy.de/nago/application/secret"
	"golang.org/x/text/language"
)

// The rename is part of the persisted secret format and must never change, otherwise stored secrets can no longer be
// decoded. The former OpenAI-compatible provider kept its name "nago.ai.openai.settings" when it became the Ollama
// provider, thus this one has a name of its own.
var _ = enum.Variant[secret.Credentials, Settings](
	enum.Rename[Settings]("nago.ai.openai.responses.settings"),
)

// Register wires this provider's factory into the global provider registry, so it becomes available only when
// the host application side-imports this package.
var _ = registerProvider()

func registerProvider() any {
	provider.Register[Settings](NewProvider)
	return nil
}

var (
	StrOpenAISettingsTitle         = i18n.MustString("nago.ai.openai.settings_title", i18n.Values{language.English: "My OpenAI Token", language.German: "Mein OpenAI Token"})
	StrOpenAISettingsName          = i18n.MustString("nago.ai.openai.settings_name", i18n.Values{language.English: "OpenAI", language.German: "OpenAI"})
	StrOpenAISettingsDescription   = i18n.MustString("nago.ai.openai.settings_desc", i18n.Values{language.English: "API key to connect to OpenAI through the Responses API, with files and web search.", language.German: "API-Schlüssel zur Anbindung von OpenAI über die Responses API, mit Dateien und Websuche."})
	StrOpenAISettingsBaseURL       = i18n.MustString("nago.ai.openai.settings_base_url", i18n.Values{language.English: "Base URL", language.German: "Basis-URL"})
	StrOpenAISettingsBaseURLDesc   = i18n.MustString("nago.ai.openai.settings_base_url_desc", i18n.Values{language.English: "Endpoint of the API including the version path. Leave empty for https://api.openai.com/v1.", language.German: "Endpunkt der API inklusive Versionspfad. Leer lassen für https://api.openai.com/v1."})
	StrOpenAISettingsMaxTokens     = i18n.MustString("nago.ai.openai.settings_max_tokens", i18n.Values{language.English: "Default max. output tokens", language.German: "Standard max. Ausgabe-Tokens"})
	StrOpenAISettingsMaxTokensDesc = i18n.MustString("nago.ai.openai.settings_max_tokens_desc", i18n.Values{language.English: "Used when a request does not set a limit itself, including the reasoning tokens. 0 = the limit of the model.", language.German: "Wird verwendet, wenn eine Anfrage selbst kein Limit setzt, einschließlich der Reasoning-Tokens. 0 = das Limit des Modells."})
	StrOpenAISettingsRPS           = i18n.MustString("nago.ai.openai.settings_rps", i18n.Values{language.English: "Requests per Second", language.German: "Anfragen pro Sekunde"})
	StrOpenAISettingsRPSDesc       = i18n.MustString("nago.ai.openai.settings_rps_desc", i18n.Values{language.English: "Limit the rate of requests against the API", language.German: "Anfragebegrenzung pro Sekunde an die API."})
)

// Settings configures the OpenAI provider. It speaks the Responses API of OpenAI statelessly, i.e. OpenAI stores
// neither the requests nor the answers, and keeps the attachments in the Files API of OpenAI.
type Settings struct {
	Name        string `value:"nago.ai.openai.settings_title"`
	Description string `label:"nago.common.label.description" lines:"3"`
	// Token is the API key, sent as Bearer token.
	Token string `style:"secret" credentialWriteOnly:"true"`
	// BaseURL is the API endpoint including the version path. Empty means [DefaultBaseURL].
	BaseURL string `label:"nago.ai.openai.settings_base_url" supportingText:"nago.ai.openai.settings_base_url_desc" json:"baseUrl" credentialAddress:"true"`
	// MaxTokens is the output token limit, including the reasoning tokens, used when [completion.Options.MaxTokens]
	// is not set. Zero omits the limit, so the limit of the model applies.
	MaxTokens int      `label:"nago.ai.openai.settings_max_tokens" supportingText:"nago.ai.openai.settings_max_tokens_desc" json:"maxTokens"`
	RPS       int      `label:"nago.ai.openai.settings_rps" supportingText:"nago.ai.openai.settings_rps_desc" json:"rps"`
	Debug     bool     `json:"debug"`
	_         struct{} `credentialName:"nago.ai.openai.settings_name" credentialDescription:"nago.ai.openai.settings_desc" credentialLogo:"https://openai.com/favicon.ico"`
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
