// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

// Package scim implements the protocol layer of a SCIM 2.0 service provider, as specified by the core schema of
// RFC 7643 and the protocol of RFC 7644. It is tolerant towards the dialects of real world identity providers,
// especially Microsoft Entra ID (with and without the aadOptscim062020 flag) and Okta, which push users and groups
// to a service provider. Resources are kept as generic JSON objects (see [Resource]), so that values are stored
// exactly as sent and unknown attributes survive. The package provides filters ([ParseFilter]), PATCH operations
// ([ParsePatch]), errors ([Error]), list responses ([ListResponse]), attribute projection ([Project]) and the
// discovery documents ([ServiceProviderConfig], [ResourceTypes] and [Schemas]). It depends on the standard library
// only and contains no storage or HTTP routing.
package scim

// ContentType is the media type of SCIM requests and responses (RFC 7644 §3.1).
const ContentType = "application/scim+json"

// Schema and message URNs of RFC 7643 and RFC 7644.
const (
	// SchemaUser is the core schema of a user resource (RFC 7643 §4.1).
	SchemaUser = "urn:ietf:params:scim:schemas:core:2.0:User"
	// SchemaGroup is the core schema of a group resource (RFC 7643 §4.2).
	SchemaGroup = "urn:ietf:params:scim:schemas:core:2.0:Group"
	// SchemaEnterpriseUser is the enterprise user extension of the user resource (RFC 7643 §4.3).
	SchemaEnterpriseUser = "urn:ietf:params:scim:schemas:extension:enterprise:2.0:User"
	// SchemaListResponse is the message schema of a query response (RFC 7644 §3.4.2).
	SchemaListResponse = "urn:ietf:params:scim:api:messages:2.0:ListResponse"
	// SchemaError is the message schema of an error response (RFC 7644 §3.12).
	SchemaError = "urn:ietf:params:scim:api:messages:2.0:Error"
	// SchemaPatchOp is the message schema of a PATCH request (RFC 7644 §3.5.2).
	SchemaPatchOp = "urn:ietf:params:scim:api:messages:2.0:PatchOp"
	// SchemaServiceProviderConfig is the schema of the service provider configuration (RFC 7643 §5).
	SchemaServiceProviderConfig = "urn:ietf:params:scim:schemas:core:2.0:ServiceProviderConfig"
	// SchemaResourceType is the schema of a resource type description (RFC 7643 §6).
	SchemaResourceType = "urn:ietf:params:scim:schemas:core:2.0:ResourceType"
	// SchemaSchema is the schema of a schema description (RFC 7643 §7).
	SchemaSchema = "urn:ietf:params:scim:schemas:core:2.0:Schema"
)

// MaxResults is the maximum number of resources, which a single query returns. It is announced by
// [ServiceProviderConfig] and enforced by [ParseQuery] and [Query.List].
const MaxResults = 200
