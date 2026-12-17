---
title: AI Management
---

AI Management connects your application to large language models. It provides provider-independent chat
sessions with a persisted history, agentic runs with tools, and a ready-made assistant: a floating chat button
on every page which acts with the permissions of the current user. Providers for Anthropic, OpenAI, Azure OpenAI,
Ollama, a local llama.cpp runtime and the Nago AI Service are included.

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
`go.wdy.de/nago/application/ai/provider/anthropic`, `.../openai`, `.../azureopenai`, `.../ollama`, `.../gollama` or
`.../nais`, see [Providers](#providers). AI Management
enables [Secret](../secret_management/) and [Settings](../settings_management/) Management and declares the
system role *AI Assistant User*.

`cfgai.Management` has the fields:

- `UseCases ai.UseCases`: the configured providers,
- `SessionUseCases session.UseCases`: persisted chat sessions,
- `Assistant *cfgai.Assistant`: the ready-made assistant.

and the methods `DecorateProviders`, see [below](#decorate-every-provider), and `OnSessionDelete`, see
[Attachments](#attachments).

## Configure a provider

1. Create a secret of the provider type (e.g. *Anthropic*) with its credentials in the vault.
2. Share it with the group *System*.
3. Optionally choose the default model and limits in the admin center under *Einstellungen* →
   *AI Assistant*.

Providers are reloaded automatically when a secret changes. A provider is only built anew when its own
credentials changed. The token of a provider secret is write-only: the vault never shows it again, and an empty
field keeps the stored token.

## Providers

| Provider (secret type)    | Package       | Credentials                                          | Attachments                              | Web research                  |
|---------------------------|---------------|------------------------------------------------------|------------------------------------------|-------------------------------|
| *Anthropic*               | `anthropic`   | API token                                            | PNG, JPEG, GIF, WEBP, PDF                | search and fetch              |
| *OpenAI*                  | `openai`      | API key                                              | PNG, JPEG, GIF, WEBP, PDF, DOCX, PPTX, XLSX | search, which also opens pages |
| *Azure OpenAI*            | `azureopenai` | endpoint, deployments, API key or service principal  | PNG, JPEG, GIF, WEBP, PDF                | search, if the resource offers it |
| *Ollama*                  | `ollama`      | address of the server, a token for Ollama Cloud      | PNG and JPEG, see [Ollama](#ollama)      | none                          |
| *Lokal (llama.cpp)*       | `gollama`     | none, a Hugging Face token for gated models          | none                                     | none                          |
| *Nago AI Service*         | `nais`        | none, see [below](#nago-ai-service)                  | PNG, JPEG, GIF, PDF                      | search and fetch              |

Text files are inlined for every provider which takes attachments; the local runtime takes them only through an
`OnAttach`, see [Attachments](#attachments). The files, the results of the web research and the thinking of a
conversation keep the provider which made them. A conversation therefore survives a change of the provider, e.g.
from the Nago AI Service to a direct connection: the new provider gets a note for each file of another one, which
names the file as not available, the summary of its web research instead of the results, and none of its thinking,
whose signature is only valid where it was made.

A model may refuse an option which an older one took, e.g. a sampling parameter or a thinking budget. The
Anthropic, OpenAI and Azure OpenAI providers then send the request again without it and leave it out for that model
from then on. This costs one request per model and option.

### Anthropic

The provider speaks the Messages API of Anthropic. Besides the token, the secret takes the value of the
`anthropic-version` header, the default output limit and the lifetime of the prompt cache, *5m* or *1h*. Prompt
caching is on by default and can be turned off.

The newest Claude models always think. With the thinking turned off, they think as little as possible, and the
provider adds the room for that to the output limit. A thinking budget becomes an effort on the models which reject
budgets: *low* up to 4096 tokens, *medium* up to 16384 tokens, *high* above. If Anthropic refuses the thinking of
the history, e.g. because it is bound to another conversation, the provider sends this one request again without
it; the session keeps it.

### OpenAI

The provider speaks the Responses API of OpenAI without storage: OpenAI keeps neither the requests nor the
answers, and the encrypted reasoning travels with the history back to the model which made it. The base URL is
optional and defaults to `https://api.openai.com/v1`.

Attachments are uploaded to the Files API of OpenAI. Of the Office files, OpenAI reads only the text. Models without
vision, like GPT-3.5, take no attachment. The web search of OpenAI also opens the pages it found, see
[Web research](#web-research). Stop sequences and metadata are ignored, and OpenAI does not hand out the
files uploaded to it again. The provider also [transcribes speech](#transcribe-speech).

### Azure OpenAI

The provider speaks the Responses API of an Azure OpenAI resource, like the OpenAI provider, including its web
search, if the resource offers it; otherwise the model answers without. The secret takes:

- *Endpunkt*: the endpoint of the resource, e.g. `https://my-resource.openai.azure.com`; the path `/openai/v1` is
  appended if it is missing,
- *Deployments*: the names of the deployments to offer as models, one per line, because Azure does not list them,
- *API-Schlüssel*: the key of the resource; leave it empty to authenticate with a service principal of Microsoft
  Entra ID instead, given by *Mandanten-ID*, *Client-ID* and *Geheimer Clientschlüssel*. The principal needs the
  role *Cognitive Services OpenAI User*. *Token-Scope* defaults to `https://cognitiveservices.azure.com/.default`.

The endpoint and the tenant are the address of the secret: if one of them changes, the stored key and client
secret are dropped, unless they are entered again. Deployments read PNG, JPEG, GIF, WEBP and PDF.

### Ollama

The provider speaks the OpenAI-compatible Chat Completions API of a local Ollama server or of Ollama Cloud. Leave
the base URL empty for a local server at `http://localhost:11434/v1`. For Ollama Cloud, enter
`https://ollama.com/v1` and its API key as token.

The provider asks the server which models are vision models; those read PNG and JPEG, other models take no
attachment. If the server cannot tell, which may happen with Ollama Cloud, every model is offered PNG and JPEG.
Ollama has no files of its own, so AI Management keeps the files of the provider and puts them into every request
which refers to them. They are deleted with their conversation like the files of any other provider. Ollama runs no
web research.

The package `provider/ollama` was the OpenAI-compatible provider of the package `provider/openai`. Its secrets keep
their stored type, so an application which used it for Ollama links `provider/ollama` instead and keeps its
secrets. The new `provider/openai` has a secret type of its own.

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
including streaming, files and the web research. If the service offers a transcription model to the instance, it also
[transcribes speech](#transcribe-speech).

## Transcribe speech

Some providers turn a recording into text. This is an optional capability next to the completions, with models of its
own, which do not appear among the chat models:

```go
speech := provider.TranscriptionsOf(prov) // option.Opt[transcription.Transcriptions]
if speech.IsNone() {
	return errors.New("the provider does not transcribe")
}

res, err := speech.Unwrap().Transcribe(ctx, subject, transcription.Options{
	Audio: transcription.Audio{
		MimeType: "audio/webm;codecs=opus", // as a browser reports it
		Open:     transcription.Bytes(recording),
	},
	Language: "de",
	Keywords: []string{"Nago", "Wokoda"},
})
// res.Text, res.Language, res.Usage
```

| Provider          | Models                                                                                     |
|-------------------|--------------------------------------------------------------------------------------------|
| *OpenAI*          | the transcription models of the account, by default `gpt-transcribe`                       |
| *Nago AI Service* | the transcription models the service offers to the instance, e.g. Voxtral; there may be none |

`Transcriptions.Models` lists them, the default first; an empty `Options.Model` selects it. A recording may have up to
25 MB. `Language` is optional and improves the result of a short recording. `Keywords` are names and terms the model
shall spell like this, and `Context` is text around the recording, e.g. the question it answers. A model which takes no
keywords gets them with the context. The result tells the duration or the tokens, depending on what the provider bills.

The common formats are FLAC, MP3, MP4, M4A, OGG, WAV and WebM, but not every model reads each of them.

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

A wrapper which embeds `provider.Provider` hides the optional capabilities, like the
[transcription](#transcribe-speech), so nothing is called past the meter. To offer them, implement
`provider.Transcriber` and wrap the transcriptions of the inner provider as well.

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
| `Dictation`          | language, terms and duration of spoken messages, see [Dictate a message](#dictate-a-message) |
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

It fails with `cfgai.ErrAssistantNotSignedIn`, `cfgai.ErrAssistantHidden`, `cfgai.ErrAssistantPending` or an error which
names the missing permissions or why no provider and model could be determined. `uicompletion.ChatOptions` offers the same
capabilities for a chat you wire yourself, e.g. `ServerTools`, `ConfirmMarked`, `Draft` and `Session`.

Neither the button nor `Assistant.ChatOptions` waits for a provider: until the default model is known, the agents have
none, the chat asks for it with the first message, and the window renders again by itself. `Assistant.Resolve` and
`Assistant.Models` may wait for the provider, so call them in the background only.

### Tell the assistant where the user is

`uicompletion.WindowContext(wnd)` renders the route, its purpose, the values the route was opened with and the
permissions of the user as text for the model. State the purpose when you register a page:

```go
cfg.RootViewWithDecoration("invoices", pageInvoices, application.Purpose("review and settle open invoices"))
```

Without a purpose, the context tells the model that the screen is undescribed. Give it to the model with
`Agent.SituationFunc`, which is evaluated for every message the user sends, every answer to a question or an approval
and every "Continue" after the turn limit:

```go
uicompletion.Agent{
	SystemPrompt: prompt,
	SituationFunc: func() string {
		return uicompletion.WindowContext(wnd)
	},
}
```

The chat puts the situation before the message, or after the answers, as a text the user does not see, and only when
it differs from the last one the model read. A user who keeps the assistant open while moving to another page thus asks
the next question, or answers a question of the model, with the new page, and the model still knows where an earlier
message was written. A situation which a [shortened history](#long-runs) left out is sent again.
`SessionUseCases.Append` and `SessionUseCases.Resolve` do the same with `AppendOptions.Situation`.

Do not put the situation into `Agent.SystemPromptFunc`: the system prompt comes before the conversation, so a prompt
which changes with every page invalidates the cache of the provider for the whole conversation, and the newest Claude
models refuse their earlier thinking, so the provider sends the request again without it. Keep `SystemPromptFunc` for
instructions which change seldom, see the [AI assistant tutorial](/docs/examples/tutorial-113-ai-assistant/).

## Settings

The operator decides in the admin center under *Einstellungen* → *AI Assistant*:

| Setting                                  | Effect                                                                     |
|------------------------------------------|----------------------------------------------------------------------------|
| *Standardmodell*                         | provider and model of all conversations; empty means the first provider and its first model |
| *Maximale Antwortlänge*                  | output tokens per answer, 0 means 32000                                    |
| *Standard-Denkaufwand*                   | how much the model thinks before an answer: *Automatisch* as the provider intends, *Aus*, *Adaptiv*, *Niedrig*, *Mittel* or *Hoch*; Ollama, the local runtime and models without thinking ignore it |
| *Nur lesender Zugriff*                   | removes every mutating tool, the model does not learn about them           |
| *Änderungen ohne Rückfrage ausführen*    | mutating tools run without approval                                        |
| *Nur bei kritischen Änderungen nachfragen* | only the changes marked as requiring approval are confirmed              |
| *Assistent ausblenden*                   | hides the button on all pages without removing the provider               |
| *Websuche erlauben*                      | the model may search the web, off by default                               |
| *Webseiten abrufen erlauben*             | the model may read web pages and PDFs, off by default                      |
| *Modell für Spracheingabe*               | turns the speech of the microphone in the chat into text, by default with the first model which is obviously one for speech; *Aus* removes the microphone, see [Dictate a message](#dictate-a-message) |

An agent which sets its own model, token limit or thinking keeps it. The thinking counts against the maximum
length of an answer; only on an older Claude model, whose thinking budget would leave no room for the answer, the
provider raises the limit.

A long answer takes time, e.g. 128000 tokens of a large model about 25 minutes. The Anthropic provider and the
[Nago AI Service](#nago-ai-service) therefore receive every answer as a stream, also for `Completions.Complete`, which
still returns it as a whole. They give up after 5 minutes in which nothing arrives, and after 30 minutes at the latest.
An answer which breaks off is an error, never a shorter answer.

## Dictate a message

The chat shows a microphone, if one of the providers offers a [transcription model](#transcribe-speech). It works out of
the box, e.g. with the [Nago AI Service](#nago-ai-service) or OpenAI: as long as the operator picks nothing under
*Modell für Spracheingabe*, the first transcription model is taken whose id or name contains `voxtral`, `whisper`,
`transcribe`, `transcription` or `transkription`. Any other model has to be picked. *Aus* removes the microphone.

The list holds the transcription models of all providers, so the chat may run with one provider and the speech with
another, e.g. because Anthropic transcribes none. The recordings go to that provider, which bills them apart from the
chat. If a picked provider is removed, only the microphone disappears.

While the user speaks, the [audio recorder](/docs/components/composite/audio_recorder/) takes the place of the
buttons below the input field. After *Done*, the text is appended to the input field, where the user checks it and
sends it; the chat never sends it by itself. AI Management does not keep the recording, and leaving the page
while the text is recognized drops it. The microphone needs HTTPS or localhost.

`AssistantOptions.Dictation` tells what your application knows about the speech:

```go
cfgai.AssistantOptions{
	Dictation: cfgai.Dictation{
		Keywords: []string{"Nago", "Wokoda"}, // spelled like this
	},
}
```

`Language` is empty by default and takes the locale of the window; `und` lets the model detect it. `MaxDuration` is
5 minutes by default.

### Add the microphone to your own input field

`Assistant.DictationOptions` resolves the microphone exactly like the chat does, including the choice of the operator and
the model which is taken without one. Use it for an input field of your own, or as `uicompletion.ChatOptions.Dictation`
of a chat you wire yourself. It returns nil if there is no microphone:

```go
mic := ai.Assistant.DictationOptions(wnd, cfgai.Dictation{Keywords: []string{"Nago", "Wokoda"}})
if mic == nil {
	return input
}

return ui.VStack(input, ui.AudioRecorder(recording, func(audio core.File) {
	go transcribe(wnd, mic, audio) // may take a while, so never wait for it on the event loop
}).MaxDuration(mic.MaxDuration))
```

The text comes from the [transcriptions](#transcribe-speech) it names. Pass on the model, the language, which already is
that of the window, and the keywords:

```go
res, err := mic.Transcriptions.Transcribe(ctx, subject, transcription.Options{
	Model:    mic.Model,
	Audio:    transcription.Audio{Name: audio.Name(), Open: audio.Open},
	Language: mic.Language,
	Keywords: mic.Keywords,
})
```

Like `Assistant.ChatOptions`, it never waits for a provider: until the model is known there is no microphone, and the
window renders again by itself.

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

Two ready-made tools work with the screen of the user: `uicompletion.ScreenTool` describes what is rendered, and
`uicompletion.OperateTool` clicks, fills in forms and opens pages, so that an assistant can try out a user interface
it has built. Both must be wired explicitly. The latter is a mutating tool, for which the same confirmation applies
as for any other. See [The screen as feedback
channel](/docs/examples/tutorial-113-ai-assistant/#the-screen-as-feedback-channel).

## Attachments

With `FileUpload`, the user attaches files of up to 32 MiB to a message. Text files are inlined and cut after
256 KiB. Images, PDFs and Office files are uploaded to the provider, if the chosen model reads them, see
[Providers](#providers); otherwise the chat refuses the file as soon as it is picked and names the types the model
reads. `UploadHint` shows a short notice next to the upload button, e.g. that attachments are sent to the AI
provider. The files a conversation uploaded to a provider are deleted there together with the conversation; the
deletion is retried until it succeeds.

The chat shows the attachments in the bubble of their message: images, including SVG, as small pictures, other files
as chips with their name. A click opens a large preview with a download. Anthropic and OpenAI do not give an uploaded
file back, thus AI Management keeps a copy of every file a conversation uploads to a provider and deletes it together
with the file. Images which a tool gave the model, e.g. a rendered page, appear in the collapsed section of the tool
calls. An SVG is shown only as an image, so a script in it never runs.

A provider declares the types per model in `model.Model.Media`; without a declaration, PNG, JPEG, GIF and PDF
apply. A provider whose API takes files only within the request, like Ollama, implements `provider.InlineFiles`,
and AI Management keeps its files.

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

With an `OnAttach`, the chat checks a picked file only when the message is sent, because the application may take
any type. An error is shown to the user and aborts the turn. `Attachment.Owner` is the id of the session, or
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

The model can search the web and read web pages. The provider runs both as server tools: Anthropic natively, the Nago AI
Service also for its other models. OpenAI and Azure OpenAI run their own web search, if the model or the resource offers
it, which also opens the pages it found, even if the fetch is not allowed; the fetch alone has no effect there. Nago
fetches nothing itself. Ollama and the local runtime ignore the tools, and a model which refuses them continues without
them. A search is billed by the provider apart from the tokens, and the queries leave the application.

The operator allows the search and the fetch in the settings, each on its own; both are off by default.
`AssistantOptions.WebResearch` follows these settings with `WebResearchGlobal`, or deviates with `WebResearchAlways` or
`WebResearchNever`. The model may search 5 times and read 10 pages per answer, each page cut to about 25000 tokens.
OpenAI and Azure OpenAI count the searches and the pages opened together, at most 15 with both allowed and 5 with the
search alone, and decide how much of a page the model reads. The chat shows every search with its hits and every page
read, and an answer with numbered links to the pages it cites. In a chat you wire yourself, set
`ChatOptions.ServerTools`, e.g. to `completion.WebResearchTools()`.

## Long runs

A run ends at `MaxTurns` steps. The chat then keeps what was done and shows the button *Fortsetzen* below the last
step, which starts one new run on the kept conversation.

When the conversation exceeds the context window of the model, the run shortens what the model reads, usually by
a summary, and retries, at most `MaxCompactions` times. The chat and the session keep the whole conversation,
further requests build on the shortened version. It goes without the thinking of the turns it kept, because a
thinking is bound to the conversation before it, and the newest Claude models would refuse it.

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
