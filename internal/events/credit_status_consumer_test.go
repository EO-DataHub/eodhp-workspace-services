package events

import (
	"testing"
	"time"

	"github.com/apache/pulsar-client-go/pulsar"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCreditStatusConsumerOptions(t *testing.T) {
	topic := "persistent://public/default/workspace-credit-status-transitions"

	opts := CreditStatusConsumerOptions(topic, "workspace-services-credit-status")

	assert.Equal(t, topic, opts.Topic)
	assert.Equal(t, "workspace-services-credit-status", opts.SubscriptionName)
	assert.Equal(t, pulsar.KeyShared, opts.Type, "Key_Shared keeps each workspace's messages in order")
	require.NotNil(t, opts.DLQ)
	assert.Equal(t, uint32(10), opts.DLQ.MaxDeliveries)
	assert.Equal(t, topic+"-dlq", opts.DLQ.DeadLetterTopic)
	assert.Equal(t, "workspace-services-credit-status-dlq", opts.DLQ.InitialSubscriptionName,
		"the dead letter topic needs a subscription, or Pulsar deletes its messages")

	require.NotNil(t, opts.NackBackoffPolicy, "retries back off instead of using Pulsar's fixed 1 minute delay")
	for redeliveries, want := range map[uint32]time.Duration{
		0:          1 * time.Minute,
		1:          2 * time.Minute,
		2:          4 * time.Minute,
		3:          8 * time.Minute,
		4:          15 * time.Minute,
		9:          15 * time.Minute,
		1000:       15 * time.Minute,
		4294967295: 15 * time.Minute,
	} {
		assert.Equal(t, want, opts.NackBackoffPolicy.Next(redeliveries), "delay after %d redeliveries", redeliveries)
	}
}
