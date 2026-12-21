package events

import (
	"fmt"
	"time"

	"github.com/apache/pulsar-client-go/pulsar"
)

// Retry delays for the credit status consumer. With 10 deliveries the last
// retry comes roughly 90 minutes after the first failure.
const (
	// CreditStatusMaxDeliveries is how many times a message is delivered
	// before it goes to the dead letter topic.
	CreditStatusMaxDeliveries   = 10
	creditStatusFirstRetryDelay = 1 * time.Minute
	creditStatusMaxRetryDelay   = 15 * time.Minute
)

// creditStatusBackoff doubles the retry delay with each redelivery, up to
// creditStatusMaxRetryDelay.
type creditStatusBackoff struct{}

func (creditStatusBackoff) Next(redeliveryCount uint32) time.Duration {
	delay := creditStatusFirstRetryDelay
	for i := uint32(0); i < redeliveryCount && delay < creditStatusMaxRetryDelay; i++ {
		delay *= 2
	}
	return min(delay, creditStatusMaxRetryDelay)
}

// CreditStatusConsumerOptions returns the subscription options for the
// credit status consumer. Key_Shared keeps the messages for one workspace
// (the message key) in order only until a message is retried: a retried
// message can arrive after a later one, so HandleTransition skips a
// transition older than one already handled. Failed messages are retried
// with a growing delay and then sent to <topic>-dlq. The dead letter topic
// gets its own subscription, <subscription>-dlq, when it is created: without
// one, Pulsar deletes the messages sent to it.
func CreditStatusConsumerOptions(topic, subscription string) pulsar.ConsumerOptions {
	return pulsar.ConsumerOptions{
		Topic:             topic,
		SubscriptionName:  subscription,
		Type:              pulsar.KeyShared,
		NackBackoffPolicy: creditStatusBackoff{},
		DLQ: &pulsar.DLQPolicy{
			MaxDeliveries:           CreditStatusMaxDeliveries,
			DeadLetterTopic:         topic + "-dlq",
			InitialSubscriptionName: subscription + "-dlq",
		},
	}
}

// NewCreditStatusConsumer subscribes to the credit status topic.
func NewCreditStatusConsumer(pulsarURL, topic, subscription string) (*EventConsumer, error) {
	client, err := pulsar.NewClient(pulsar.ClientOptions{URL: pulsarURL})
	if err != nil {
		return nil, fmt.Errorf("could not create Pulsar client: %w", err)
	}

	consumer, err := client.Subscribe(CreditStatusConsumerOptions(topic, subscription))
	if err != nil {
		client.Close()
		return nil, fmt.Errorf("could not create Pulsar consumer: %w", err)
	}

	return &EventConsumer{client: client, consumer: consumer}, nil
}
