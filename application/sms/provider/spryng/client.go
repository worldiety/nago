// Copyright (c) 2025 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

package spryng

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/worldiety/option"
	"go.wdy.de/nago/application/sms/message"
	"go.wdy.de/nago/application/sms/provider"
	"go.wdy.de/nago/pkg/xhttp"
)

const (
	// requestTimeout limits a single request. An SMS waits for the answer of the former one.
	requestTimeout = 30 * time.Second

	// totalTimeout also contains the time, in which a request waits for the rate limit.
	totalTimeout = time.Minute
)

type SMS struct {
	Body       string   `json:"body"`
	Encoding   string   `json:"encoding"`
	Route      string   `json:"route"`
	Originator string   `json:"originator"`
	Recipients []string `json:"recipients"` // Empfängernummer im MSISDN Format (E.164-Format)
	Reference  string   `json:"reference,omitempty"`
}

type SMSResponse struct {
	Id          string    `json:"id"`
	Encoding    string    `json:"encoding"`
	Originator  string    `json:"originator"`
	Body        string    `json:"body"`
	Reference   string    `json:"reference"`
	Credits     float64   `json:"credits"`
	ScheduledAt time.Time `json:"scheduled_at"`
	CanceledAt  string    `json:"canceled_at"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	Links       struct {
		Self string `json:"self"`
	} `json:"links"`
}

// listResponse is a page of the sent messages.
type listResponse struct {
	LastPage int           `json:"last_page"`
	Data     []SMSResponse `json:"data"`
}

type Client struct {
	token string
	cl    *http.Client
	group *xhttp.RequestGroup
	base  string
}

func NewClient(settings Settings) *Client {
	return &Client{
		token: settings.Token,
		cl: &http.Client{
			// a redirected POST would become a GET, whose response tells nothing about the message
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		group: xhttp.NewRequestGroup().RateLimit(settings.RPS),
		base:  "https://rest.spryngsms.com/v1",
	}
}

// Send returns an error, which matches [provider.ErrRejected], [provider.ErrNotSent] or none of them, if the outcome is
// unknown.
func (c *Client) Send(reference string, sms message.SendRequested) (SMSResponse, error) {
	if err := checkOriginator(sms.Originator); err != nil {
		return SMSResponse{}, fmt.Errorf("%w: %w", provider.ErrRejected, err)
	}

	msg := SMS{
		Body:       sms.Body,
		Encoding:   "auto",
		Route:      "business",
		Originator: string(sms.Originator),
		Recipients: []string{sms.Recipient.String()},
		Reference:  reference,
	}

	ctx, cancel := context.WithTimeout(context.Background(), totalTimeout)
	defer cancel()

	var resp SMSResponse
	err := c.request(ctx).
		BodyJSON(msg).
		ToJSON(&resp).
		Post()

	if err != nil {
		return resp, classify(err)
	}

	if resp.Id == "" {
		return resp, fmt.Errorf("the response contains no message id")
	}

	return resp, nil
}

// FindByReference returns the message, which has been sent with exactly the given reference.
func (c *Client) FindByReference(reference string) (option.Opt[SMSResponse], error) {
	var none option.Opt[SMSResponse]
	if reference == "" {
		return none, fmt.Errorf("an empty reference identifies no message")
	}

	ctx, cancel := context.WithTimeout(context.Background(), totalTimeout)
	defer cancel()

	var resp listResponse
	err := c.request(ctx).
		Query("filters[reference]", reference).
		Query("limit", "100"). // the hard limit
		ToJSON(&resp).
		Get()

	if err != nil {
		return none, err
	}

	// the filter also returns messages, whose reference just contains the given one
	for _, msg := range resp.Data {
		if msg.Reference == reference && msg.Id != "" {
			return option.Some(msg), nil
		}
	}

	if resp.Data == nil || resp.LastPage > 1 {
		return none, fmt.Errorf("the response does not tell, whether the message %s exists", reference)
	}

	return none, nil
}

// request prepares a request to the messages.
func (c *Client) request(ctx context.Context) *xhttp.Request {
	return xhttp.NewRequest().
		Context(ctx).
		Client(c.cl).
		Group(c.group).
		BaseURL(c.base).
		URL("messages").
		Timeout(requestTimeout).
		Assert2xx(true).
		BearerAuthentication(c.token)
}

// classify tells what the documented status codes mean for a message, see also https://docs.spryngsms.com. Any other
// error, e.g. a timeout or the status of a gateway in between, leaves open whether the message has been accepted.
func classify(err error) error {
	var status xhttp.UnexpectedStatusCodeError
	if errors.As(err, &status) {
		switch status.StatusCode {
		case http.StatusTooManyRequests, http.StatusInternalServerError, http.StatusServiceUnavailable:
			return fmt.Errorf("%w: %w", provider.ErrNotSent, err)
		case http.StatusUnauthorized, http.StatusNotFound, http.StatusMethodNotAllowed, http.StatusUnprocessableEntity:
			return fmt.Errorf("%w: %w", provider.ErrRejected, err)
		default:
			return err
		}
	}

	// without a connection, nothing has been transferred
	var op *net.OpError
	if errors.As(err, &op) && op.Op == "dial" {
		return fmt.Errorf("%w: %w", provider.ErrNotSent, err)
	}

	return err
}

// checkOriginator reports an originator, which Spryng does not accept. It is not shortened, because the recipient would
// see a different sender, and a shortened number belongs to somebody else.
func checkOriginator(originator message.Originator) error {
	s := string(originator)
	if s != "" && strings.Trim(s, "0123456789") == "" {
		if len(s) > 14 {
			return fmt.Errorf("originator %q has more than 14 digits", s)
		}

		return nil
	}

	if utf8.RuneCountInString(s) > 11 {
		return fmt.Errorf("originator %q has more than 11 characters", s)
	}

	return nil
}
