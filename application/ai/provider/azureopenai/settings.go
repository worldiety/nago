// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package azureopenai

import (
	"github.com/worldiety/enum"
	"github.com/worldiety/i18n"
	"go.wdy.de/nago/application/ai/provider"
	"go.wdy.de/nago/application/secret"
	"golang.org/x/text/language"
)

// The rename is part of the persisted secret format and must never change, otherwise stored secrets can no longer be
// decoded.
var _ = enum.Variant[secret.Credentials, Settings](
	enum.Rename[Settings]("nago.ai.azure_openai.settings"),
)

// Register wires this provider's factory into the global provider registry, so it becomes available only when
// the host application side-imports this package.
var _ = registerProvider()

func registerProvider() any {
	provider.Register[Settings](NewProvider)
	return nil
}

var (
	StrAzureSettingsTitle            = i18n.MustString("nago.ai.azure_openai.settings_title", i18n.Values{language.English: "My Azure OpenAI resource", language.German: "Meine Azure-OpenAI-Ressource"})
	StrAzureSettingsName             = i18n.MustString("nago.ai.azure_openai.settings_name", i18n.Values{language.English: "Azure OpenAI", language.German: "Azure OpenAI"})
	StrAzureSettingsDescription      = i18n.MustString("nago.ai.azure_openai.settings_desc", i18n.Values{language.English: "Connect the deployments of an Azure OpenAI resource through the Responses API, with files and web search. Authenticates with an API key or with a service principal of Microsoft Entra ID.", language.German: "Anbindung der Deployments einer Azure-OpenAI-Ressource über die Responses API, mit Dateien und Websuche. Anmeldung mit einem API-Schlüssel oder einem Dienstprinzipal von Microsoft Entra ID."})
	StrAzureSettingsEndpoint         = i18n.MustString("nago.ai.azure_openai.settings_endpoint", i18n.Values{language.English: "Endpoint", language.German: "Endpunkt"})
	StrAzureSettingsEndpointDesc     = i18n.MustString("nago.ai.azure_openai.settings_endpoint_desc", i18n.Values{language.English: "Endpoint of the resource, e.g. https://my-resource.openai.azure.com. The path /openai/v1 is appended, if it is missing.", language.German: "Endpunkt der Ressource, z.B. https://my-resource.openai.azure.com. Der Pfad /openai/v1 wird ergänzt, falls er fehlt."})
	StrAzureSettingsDeployments      = i18n.MustString("nago.ai.azure_openai.settings_deployments", i18n.Values{language.English: "Deployments", language.German: "Deployments"})
	StrAzureSettingsDeploymentsDesc  = i18n.MustString("nago.ai.azure_openai.settings_deployments_desc", i18n.Values{language.English: "Names of the deployments to offer as models, one per line. Azure does not list them itself.", language.German: "Namen der Deployments, die als Modelle angeboten werden, eines pro Zeile. Azure listet sie nicht selbst auf."})
	StrAzureSettingsAPIKey           = i18n.MustString("nago.ai.azure_openai.settings_api_key", i18n.Values{language.English: "API key", language.German: "API-Schlüssel"})
	StrAzureSettingsAPIKeyDesc       = i18n.MustString("nago.ai.azure_openai.settings_api_key_desc", i18n.Values{language.English: "Key of the resource. Leave it empty to authenticate with the service principal below.", language.German: "Schlüssel der Ressource. Leer lassen, um sich mit dem Dienstprinzipal unten anzumelden."})
	StrAzureSettingsTenantID         = i18n.MustString("nago.ai.azure_openai.settings_tenant_id", i18n.Values{language.English: "Tenant ID", language.German: "Mandanten-ID"})
	StrAzureSettingsTenantIDDesc     = i18n.MustString("nago.ai.azure_openai.settings_tenant_id_desc", i18n.Values{language.English: "Directory (tenant) ID of Microsoft Entra ID, for the service principal.", language.German: "Verzeichnis-ID (Mandant) von Microsoft Entra ID, für den Dienstprinzipal."})
	StrAzureSettingsClientID         = i18n.MustString("nago.ai.azure_openai.settings_client_id", i18n.Values{language.English: "Client ID", language.German: "Client-ID"})
	StrAzureSettingsClientIDDesc     = i18n.MustString("nago.ai.azure_openai.settings_client_id_desc", i18n.Values{language.English: "Application (client) ID of the service principal, which has the role Cognitive Services OpenAI User.", language.German: "Anwendungs-ID (Client) des Dienstprinzipals, der die Rolle Cognitive Services OpenAI User hat."})
	StrAzureSettingsClientSecret     = i18n.MustString("nago.ai.azure_openai.settings_client_secret", i18n.Values{language.English: "Client secret", language.German: "Geheimer Clientschlüssel"})
	StrAzureSettingsClientSecretDesc = i18n.MustString("nago.ai.azure_openai.settings_client_secret_desc", i18n.Values{language.English: "Secret of the service principal.", language.German: "Geheimer Schlüssel des Dienstprinzipals."})
	StrAzureSettingsScope            = i18n.MustString("nago.ai.azure_openai.settings_scope", i18n.Values{language.English: "Token scope", language.German: "Token-Scope"})
	StrAzureSettingsScopeDesc        = i18n.MustString("nago.ai.azure_openai.settings_scope_desc", i18n.Values{language.English: "Scope of the token of the service principal. Leave empty for https://cognitiveservices.azure.com/.default.", language.German: "Scope des Tokens des Dienstprinzipals. Leer lassen für https://cognitiveservices.azure.com/.default."})
	StrAzureSettingsMaxTokens        = i18n.MustString("nago.ai.azure_openai.settings_max_tokens", i18n.Values{language.English: "Default max. output tokens", language.German: "Standard max. Ausgabe-Tokens"})
	StrAzureSettingsMaxTokensDesc    = i18n.MustString("nago.ai.azure_openai.settings_max_tokens_desc", i18n.Values{language.English: "Used when a request does not set a limit itself, including the reasoning tokens. 0 = the limit of the model.", language.German: "Wird verwendet, wenn eine Anfrage selbst kein Limit setzt, einschließlich der Reasoning-Tokens. 0 = das Limit des Modells."})
	StrAzureSettingsRPS              = i18n.MustString("nago.ai.azure_openai.settings_rps", i18n.Values{language.English: "Requests per Second", language.German: "Anfragen pro Sekunde"})
	StrAzureSettingsRPSDesc          = i18n.MustString("nago.ai.azure_openai.settings_rps_desc", i18n.Values{language.English: "Limit the rate of requests against the API", language.German: "Anfragebegrenzung pro Sekunde an die API."})
)

// Settings configures the Azure OpenAI provider. It speaks the Responses API of an Azure OpenAI resource like the
// OpenAI provider, see the package openai, and authenticates with the API key of the resource or, without one, with
// a service principal of Microsoft Entra ID.
//
// The endpoint and the tenant are the address of the secret values: if one of them changes, the stored key and
// secret are dropped, unless they are entered again, see the package secret.
type Settings struct {
	Name        string `value:"nago.ai.azure_openai.settings_title"`
	Description string `label:"nago.common.label.description" lines:"3"`
	// Endpoint is the endpoint of the resource, e.g. https://my-resource.openai.azure.com, see [BaseURL].
	Endpoint string `label:"nago.ai.azure_openai.settings_endpoint" supportingText:"nago.ai.azure_openai.settings_endpoint_desc" json:"endpoint" credentialAddress:"true"`
	// Deployments are the names of the deployments, one per line or separated by commas, see [DeploymentNames].
	Deployments string `label:"nago.ai.azure_openai.settings_deployments" supportingText:"nago.ai.azure_openai.settings_deployments_desc" lines:"3" json:"deployments"`
	// APIKey is the key of the resource, sent as api-key header. Without, the service principal authenticates.
	APIKey string `label:"nago.ai.azure_openai.settings_api_key" supportingText:"nago.ai.azure_openai.settings_api_key_desc" style:"secret" credentialWriteOnly:"true" json:"apiKey"`
	// TenantID, ClientID and ClientSecret are the service principal, which gets its tokens with the client credentials
	// flow of Microsoft Entra ID.
	TenantID     string `label:"nago.ai.azure_openai.settings_tenant_id" supportingText:"nago.ai.azure_openai.settings_tenant_id_desc" json:"tenantId" credentialAddress:"true"`
	ClientID     string `label:"nago.ai.azure_openai.settings_client_id" supportingText:"nago.ai.azure_openai.settings_client_id_desc" json:"clientId"`
	ClientSecret string `label:"nago.ai.azure_openai.settings_client_secret" supportingText:"nago.ai.azure_openai.settings_client_secret_desc" style:"secret" credentialWriteOnly:"true" json:"clientSecret"`
	// Scope is the scope of the token. Empty means [DefaultScope].
	Scope     string   `label:"nago.ai.azure_openai.settings_scope" supportingText:"nago.ai.azure_openai.settings_scope_desc" json:"scope"`
	MaxTokens int      `label:"nago.ai.azure_openai.settings_max_tokens" supportingText:"nago.ai.azure_openai.settings_max_tokens_desc" json:"maxTokens"`
	RPS       int      `label:"nago.ai.azure_openai.settings_rps" supportingText:"nago.ai.azure_openai.settings_rps_desc" json:"rps"`
	Debug     bool     `json:"debug"`
	_         struct{} `credentialName:"nago.ai.azure_openai.settings_name" credentialDescription:"nago.ai.azure_openai.settings_desc" credentialLogo:"https://azure.microsoft.com/favicon.ico"`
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
