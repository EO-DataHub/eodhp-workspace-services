package emails

import (
	"context"
	"fmt"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"
	"github.com/aws/aws-sdk-go-v2/service/sesv2/types"
)

// sendTimeout bounds each call to SES.
const sendTimeout = 10 * time.Second

// Sender sends a plain text email.
type Sender interface {
	Send(ctx context.Context, from, to, subject, body string) error
}

// SESClient is the part of the SES client SESSender uses.
type SESClient interface {
	SendEmail(ctx context.Context, input *sesv2.SendEmailInput, optFns ...func(*sesv2.Options)) (*sesv2.SendEmailOutput, error)
}

// SESSender sends plain text emails through SES.
type SESSender struct {
	Client SESClient
}

// Send sends one plain text email in UTF-8.
func (s *SESSender) Send(ctx context.Context, from, to, subject, body string) error {
	input := &sesv2.SendEmailInput{
		FromEmailAddress: aws.String(from),
		Destination: &types.Destination{
			ToAddresses: []string{to},
		},
		Content: &types.EmailContent{
			Simple: &types.Message{
				Subject: &types.Content{
					Data:    aws.String(subject),
					Charset: aws.String("UTF-8"),
				},
				Body: &types.Body{
					Text: &types.Content{
						Data:    aws.String(body),
						Charset: aws.String("UTF-8"),
					},
				},
			},
		},
	}

	ctx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()

	if _, err := s.Client.SendEmail(ctx, input); err != nil {
		return fmt.Errorf("failed to send email: %v", err)
	}
	return nil
}
