---
title: AI Management
---

AI Management connects your application to large language models. It provides provider-independent chat
sessions with a persisted history, agentic runs with tools, and a ready-made assistant: a floating chat button
on every page which acts with the permissions of the current user. Providers for Anthropic, OpenAI-compatible
servers (including Ollama), a local llama.cpp runtime and the Nago AI Service are included.

![Assistant settings](settings.webp)

## Enable

```go
import (
	cfgai "go.wdy.de/nago/application/ai/cfg"
	_ "go.wdy.de/nago/application/ai/provider/anthropic" // link each provider you want to offer
)

ai := std.Must(cfgai.Enable(cfg)) // cfgai.Management
```

Providers register themselves when their package is linked: blank-import
`go.wdy.de/nago/application/ai/provider/anthropic`, `.../openai`, `.../gollama` or `.../nais`. AI Management
enables [Secret](../secret_management/) and [Settings](../settings_management/) Management and declares the
system role *AI Assistant User*.

`cfgai.Management` has the fields:

- `UseCases ai.UseCases`: the configured providers,
- `SessionUseCases session.UseCases`: persisted chat sessions,
- `Assistant *cfgai.Assistant`: the ready-made assistant.

and the methods `DecorateProviders`, see [below](#decorate-every-provider), and `OnSessionDelete`, see
[Attachments](#attachments).

## Configure a provider

1. Create a secret of the provider type (e.g. *Anthropic*) with the API token in the vault.
2. Share it with the group *System*.
3. Optionally choose the default model and limits in the admin center under *Einstellungen* →
   *AI Assistant*.

Providers are reloaded automatically when a secret changes. A provider is only built anew when its own
credentials changed. The token of a provider secret is write-only: the vault never shows it again, and an empty
field keeps the stored token.

## Nago AI Service

Instead of keeping provider credentials in every instance, an instance can use the Nago AI Service (NAIS), a gateway
to several providers, which counts the tokens of every instance for the billing. Link its package:

```go
import _ "go.wdy.de/nago/application/ai/provider/nais"
```

The provider *Nago AI Service* then appears by itself, no secret is needed: the instance enrolls like with the Nago
Mail Service. A public https origin is called back under `/api/nago/v1/ai/nonce/`, a local instance like
`http://localhost:3000` is admitted if it calls from an address the service knows. The service decides which models
the instance may call and which is its default.

| Variable | Meaning |
|---|---|
| `NAGO_AI_SERVICE` | Endpoint of the service, default `https://ai.worldiety.nago.app`. `off` or an empty value disables it. |
| `NAGO_AI_SERVICE_TOKEN` | Optional refresh token issued by the operator of the service, for instances that cannot enroll themselves. |

The service speaks the Messages API of Anthropic, so the provider is the Anthropic provider pointed at the service,
including streaming, files and the web research.

## Decorate every provider

An application that meters or limits the use of AI per subject wraps every provider, those of the vault as well as
services like the Nago AI Service:

```go
ai, err := cfgai.Enable(cfg)
// ...
if err := ai.DecorateProviders("usage", func(p provider.Provider) (provider.Provider, error) {
	return aiusage.Wrap(store, p), nil // your own wrapper
}); err != nil {
	return err // refuse to start without metering
}
```

The providers are reloaded at once, and an error of the decorator is returned. Registering the same name again
replaces the decorator instead of wrapping twice. Later reloads, e.g. after a secret changed, decorate again and
leave out a provider its decorator fails on. A decorator must keep the identity of the provider, must keep its state,
like counters, outside of the wrapper, and should also account a stream its consumer stops early. Resolve providers
by their id whenever needed instead of keeping them, and check after configuring with `FindAllProvider` that every
provider is wrapped, if an unmetered call must never happen.

## Add the assistant

Decorate every page with the assistant button:

```go
scaffold := cfg.NewScaffold().Decorator()
cfg.SetDecorator(func(wnd core.Window, view core.View) core.View {
	return scaffold(wnd, ai.Assistant.Decorate(wnd, view, cfgai.AssistantOptions{
		Title:   "Assistant",
		History: true,
	}))
})
```

Users need the role *AI Assistant User* (`cfgai.RoleAssistantUser`); without it, without a provider or when an
operator hides the assistant, the view is returned unchanged and the reason is logged.

The assistant follows the user from page to page within a browser tab: it stays open and keeps the draft and,
with `History`, the conversation, including a run which still works. This is kept per user, so somebody who signs
in within the same tab never sees the assistant of the former user. On a small screen the panel fits the window.

`cfgai.AssistantOptions` has the fields:

| Field                | Meaning                                                                                  |
|----------------------|------------------------------------------------------------------------------------------|
| `Title`              | heading of the panel, default the name of the provider                                   |
| `Label`, `Corner`    | caption and corner of the button, default bottom right                                   |
| `Tags`               | scope the history; use one tag for the whole application, so that a conversation follows the user |
| `Agents`             | the selectable personas with their system prompt, tools and model, usually exactly one   |
| `History`            | persists conversations and offers the history                                            |
| `FileUpload`, `UploadHint`, `OnAttach` | attachments, see [Attachments](#attachments)                           |
| `AskUser`            | lets the model ask a clarifying question during a run                                    |
| `DisableCurrentTime` | removes the built-in tool which tells the model the current date and time                |
| `MaxTurns`           | bounds the steps of a run per question, default 128, see [Long runs](#long-runs)         |
| `MaxCompactions`     | bounds how often a run may shorten the history, default 4                                |
| `WebResearch`        | web search and fetch, see [Web research](#web-research)                                  |
| `Confirmation`       | which changes the user approves, see [Tools and approvals](#tools-and-approvals)         |
| `Delegation`         | lets the model hand tasks to sub-agents, see [Long runs](#long-runs)                     |

Everything else is decided by the operator in the [settings](#settings).

### Open the assistant from a page

`Assistant.Open` opens the floating assistant and puts a draft into its input field. The user still decides to
send it, so a page never starts a model call by itself. `Assistant.Available` tells whether the assistant is shown
in the window:

```go
ui.SecondaryButton(func() {
	ai.Assistant.Open(wnd, "Which invoices are overdue?")
}).Title("Ask the assistant").Visible(ai.Assistant.Available(wnd))
```

### Embed the chat into a page

`Assistant.ChatOptions` resolves provider, model and the settings of the operator exactly like the button, so an
embedded chat runs with the same safety settings. `Corner` and `Label` only apply to the button:

```go
opts, err := ai.Assistant.ChatOptions(wnd, cfgai.AssistantOptions{
	Title:   "Invoices",
	Tags:    []string{"myapp:invoices"},
	History: true,
})
if err != nil {
	return alert.BannerError(err)
}

return uicompletion.Chat(wnd, opts)
```

It fails with `cfgai.ErrAssistantNotSignedIn`, `cfgai.ErrAssistantHidden` or an error which names the missing
permissions or why no provider and model could be determined. `uicompletion.ChatOptions` offers the same
capabilities for a chat you wire yourself, e.g. `ServerTools`, `ConfirmMarked`, `Draft` and `Session`.

### Tell the assistant where the user is

`uicompletion.WindowContext(wnd)` renders the route, its purpose, the values the route was opened with and the
permissions of the user as text for the system prompt. State the purpose when you register a page:

```go
cfg.RootViewWithDecoration("invoices", pageInvoices, application.Purpose("review and settle open invoices"))
```

Without a purpose, the context tells the model that the screen is undescribed. Use it in
`Agent.SystemPromptFunc`, which is evaluated for every question, see the
[AI assistant tutorial](/docs/examples/tutorial-113-ai-assistant/).

## Settings

The operator decides in the admin center under *Einstellungen* → *AI Assistant*:

| Setting                                  | Effect                                                                     |
|------------------------------------------|----------------------------------------------------------------------------|
| *Standardmodell*                         | provider and model of all conversations; empty means the first provider and its first model |
| *Maximale Antwortlänge*                  | output tokens per answer, 0 means 32000                                    |
| *Nur lesender Zugriff*                   | removes every mutating tool, the model does not learn about them           |
| *Änderungen ohne Rückfrage ausführen*    | mutating tools run without approval                                        |
| *Nur bei kritischen Änderungen nachfragen* | only the changes marked as requiring approval are confirmed              |
| *Assistent ausblenden*                   | hides the button on all pages without removing the provider               |
| *Websuche erlauben*                      | the model may search the web, off by default                               |
| *Webseiten abrufen erlauben*             | the model may read web pages and PDFs, off by default                      |

An agent which sets its own model or token limit keeps it.

## Tools and approvals

Tools are `completion.Tool` values, e.g. built with `completion.NewUseCaseTool` from a use case. A tool receives
the subject of the user, so it can only do what the user could do by hand. Mark a tool which changes data with
`AsMutating(effect)`. By default the user approves every call of a mutating tool before it runs; a declined call
is reported to the model as an error.

Mark the critical tools, e.g. deleting data or granting rights, with `RequireApproval()`, or decide per call with
`ApprovalFor`:

```go
tool := completion.NewUseCaseTool("delete_invoices", "Deletes the given invoices.", invoices.Delete).
	AsMutating("Deletes invoices.")

tool.ApprovalFor = func(subject auth.Subject, call completion.ToolCall) (bool, string, error) {
	var req DeleteInvoices
	if err := json.Unmarshal(call.Arguments, &req); err != nil {
		return false, "", err
	}

	return len(req.IDs) > 1, fmt.Sprintf("Deletes %d invoices.", len(req.IDs)), nil
}
```

`ApprovalFor` is consulted only when the run confirms marked tools. The second result is the text shown to the
user; empty means the effect of `AsMutating`. `AssistantOptions.Confirmation` selects the mode:

| Value                | The user approves                                                                    |
|----------------------|--------------------------------------------------------------------------------------|
| `ConfirmationGlobal` | as the operator decided, by default every change                                     |
| `ConfirmationAlways` | every change                                                                         |
| `ConfirmationMarked` | only calls of marked tools and calls which `ApprovalFor` holds                       |
| `ConfirmationNever`  | nothing                                                                              |

Pending approvals appear as cards in the conversation below the last step. With more than one, the user executes
or declines all of them at once. With `History`, a pending decision survives closing the chat, a navigation and a
restart.

`Tool.View` shows the outcome of a call in the chat, e.g. a button which opens the page the model suggests. The
chat renders it below the call and again when the conversation is restored, so the view must depend only on the
arguments and the result of the call. Give its actions a key derived from the arguments.

## Attachments

With `FileUpload`, the user attaches files of up to 32 MiB to a message. Images and PDFs are uploaded to the
provider, text files are inlined and cut after 256 KiB. `UploadHint` shows a short notice next to the upload
button, e.g. that attachments are sent to the AI provider. The files a conversation uploaded to a provider are
deleted there together with the conversation; the deletion is retried until it succeeds.

`OnAttach` takes over an attachment before the built-in handling, e.g. a workbook which your application stores
and your tools work on. Return the content the model reads instead. `completion.Text.Display` is what the user sees
instead of the text for the model:

```go
OnAttach: func(subject auth.Subject, a uicompletion.Attachment) ([]completion.Content, bool, error) {
	if a.Mime != "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" {
		return nil, false, nil // the built-in handling
	}

	// store a.Data for the conversation a.Owner, then tell the model where it is
	return []completion.Content{completion.Text{
		Text:    "The user attached the workbook " + a.Name + ". Read it with the tool read_workbook.",
		Display: "📎 " + a.Name,
	}}, true, nil
},
```

An error is shown to the user and aborts the turn. `Attachment.Owner` is the id of the session, or
`file.TransientOwner` for a chat without history. A tool finds the conversation it runs in with
`session.IDOf(subject.Context())`. Delete what you keep per conversation with a hook:

```go
ai.OnSessionDelete(func(id session.ID) error {
	// delete what the application keeps for the conversation id
	return nil
})
```

The hook runs right before a session is deleted, also for each of its child sessions. An error aborts the
deletion.

## Web research

The model can search the web and read web pages. The provider runs both as server tools: Anthropic natively, the
Nago AI Service also for its other models. Nago fetches nothing itself. Other providers ignore the tools, and a
model which refuses them continues without them. A search is billed by the provider apart from the tokens, and the
queries leave the application.

The operator allows the search and the fetch in the settings, each on its own; both are off by default.
`AssistantOptions.WebResearch` follows these settings with `WebResearchGlobal`, or deviates with
`WebResearchAlways` or `WebResearchNever`. The model may search 5 times and read 10 pages per answer, each page
cut to about 25000 tokens. The chat shows every search with its hits and every page read, and an answer with
numbered links to the pages it cites. In a chat you wire yourself, set `ChatOptions.ServerTools`, e.g. to
`completion.WebResearchTools()`.

## Long runs

A run ends at `MaxTurns` steps. The chat then keeps what was done and shows the button *Fortsetzen* below the last
step, which starts one new run on the kept conversation.

When the conversation exceeds the context window of the model, the run shortens what the model reads, usually by
a summary, and retries, at most `MaxCompactions` times. The chat and the session keep the whole conversation,
further requests build on the shortened version.

A chat which opens a conversation with a running run shows how far it got and follows it, also in another window.
A user who may only read the conversation sees its persisted state without a stop button.

With `Delegation` (`uicompletion.DelegationOptions`), the model hands independent tasks to sub-agents which work in
parallel, optionally as background tasks. The chat shows a card per task with its time, its step and what it does
right now. Sub-agents cannot ask the user: they stay read-only whenever every change must be confirmed or the
operator's read-only setting is active. When only marked changes are confirmed, sub-agents with `AllowMutating` get
the mutating tools which are not marked.

## History

With `History`, every conversation is a persisted session. The history lists only the conversations of the user,
also for an administrator, and the user deletes a conversation there. After the first meaningful turn, the model
summarizes the conversation into a short title once. Empty conversations are not kept.

The heads of the sessions (`session.Summary`) live in the [derived store](/docs/concepts/persistence/#derived-stores)
`nago.ai.session.head`, so that the history, the lookup of the conversation to continue and the deletion read the
sessions of one person instead of every session. A restore invalidates the heads, and they are rebuilt in the
background.

## Use cases

| Use case                                   | Description                                                   |
|--------------------------------------------|---------------------------------------------------------------|
| `UseCases.FindAllProvider`                 | Lists the configured providers.                               |
| `UseCases.FindProviderByID`, `FindProviderByName` | Look up a provider.                                    |
| `UseCases.ReloadProvider`                  | Rebuilds the providers from the vault.                        |
| `SessionUseCases.Create`                   | Creates a chat session.                                       |
| `SessionUseCases.FindByID`, `FindAll`      | Load sessions visible to the subject; `FindAllOptions.CreatedBy` restricts them to one user. |
| `SessionUseCases.FindSummaries`            | Lists the heads of the sessions, e.g. for a history, without reading the conversations. |
| `SessionUseCases.FindResumable`            | Finds the conversation of the subject which waits on a decision, which a new chat continues. |
| `SessionUseCases.Append`                   | Adds a user message and runs the completion, agentic when tools are set. |
| `SessionUseCases.Resolve`                  | Answers a pending question or tool approval and continues.    |
| `SessionUseCases.Dismiss`                  | Closes pending decisions and cancels background tasks.        |
| `SessionUseCases.Rename`, `Delete`         | Rename or delete a session.                                   |

A list of the conversations of a user must set `FindAllOptions.CreatedBy`: a subject with the global permission
`nago.ai.session.find_all`, e.g. an administrator, otherwise sees the conversations of everyone.

## Permissions

| Permission                      | Allows to                         |
|---------------------------------|-----------------------------------|
| `nago.ai.provider.find_all`     | list providers                    |
| `nago.ai.provider.find_by_id`   | view a provider                   |
| `nago.ai.provider.find_by_name` | view a provider by name           |
| `nago.ai.provider.reload`       | reload providers                  |
| `nago.ai.model.find_all`        | list models                       |
| `nago.ai.session.create`        | create sessions                   |
| `nago.ai.session.find_by_id`    | view a session                    |
| `nago.ai.session.find_all`      | list sessions                     |
| `nago.ai.session.append`        | send messages, answer decisions   |
| `nago.ai.session.rename`        | rename sessions                   |
| `nago.ai.session.delete`        | delete sessions                   |

The system role `nago.ai.assistant.user` contains `provider.find_all`, `model.find_all` and
`session.create`. It grants no access to business data: the assistant acts with the permissions of its user.
Sessions are registered as a [ReBAC](../rebac_management/) resource.

## UI

AI Management has no admin page of its own. Providers are configured in the
[vault](../secret_management/), the assistant in the settings card *AI Assistant*.

## Related

- [Tutorial: AI](/docs/examples/tutorial-77-ai/) shows sessions, agentic runs, file upload and drive tools.
- [Tutorial: AI assistant](/docs/examples/tutorial-113-ai-assistant/) adds the assistant to a complete
  application, together with [requirements](../speclink_management/).
