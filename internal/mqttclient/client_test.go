package mqttclient

import (
	"encoding/json"
	"errors"
	"reflect"
	"sort"
	"sync"
	"testing"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"

	"github.com/AMcPherran/stri-data-bridge/internal/vision"
)

// fakeToken is an already-completed MQTT token.
type fakeToken struct{ err error }

func (t fakeToken) Wait() bool                     { return true }
func (t fakeToken) WaitTimeout(time.Duration) bool { return true }
func (t fakeToken) Done() <-chan struct{} {
	ch := make(chan struct{})
	close(ch)
	return ch
}
func (t fakeToken) Error() error { return t.err }

// fakeMessage is a retained message delivered on subscribe.
type fakeMessage struct {
	topic   string
	payload []byte
}

func (m fakeMessage) Duplicate() bool   { return false }
func (m fakeMessage) Qos() byte         { return 0 }
func (m fakeMessage) Retained() bool    { return true }
func (m fakeMessage) Topic() string     { return m.topic }
func (m fakeMessage) MessageID() uint16 { return 0 }
func (m fakeMessage) Payload() []byte   { return m.payload }
func (m fakeMessage) Ack()              {}

type publishCall struct {
	topic    string
	retained bool
	payload  []byte
}

// fakeBroker records publishes and replays retained messages on subscribe.
// Methods the client doesn't use fall through to the nil embedded interface
// and panic, which flags any new broker interaction the tests don't cover.
type fakeBroker struct {
	mqtt.Client

	mu           sync.Mutex
	published    []publishCall
	failTopics   map[string]bool
	retained     []fakeMessage
	subscribed   []string
	unsubscribed []string
}

func (b *fakeBroker) Publish(topic string, _ byte, retained bool, payload interface{}) mqtt.Token {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.failTopics[topic] {
		return fakeToken{err: errors.New("broker refused")}
	}
	b.published = append(b.published, publishCall{topic, retained, payload.([]byte)})
	return fakeToken{}
}

func (b *fakeBroker) Subscribe(topic string, _ byte, cb mqtt.MessageHandler) mqtt.Token {
	b.mu.Lock()
	b.subscribed = append(b.subscribed, topic)
	retained := append([]fakeMessage(nil), b.retained...)
	b.mu.Unlock()
	for _, m := range retained {
		cb(b, m)
	}
	return fakeToken{}
}

func (b *fakeBroker) Unsubscribe(topics ...string) mqtt.Token {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.unsubscribed = append(b.unsubscribed, topics...)
	return fakeToken{}
}

func (b *fakeBroker) calls() []publishCall {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]publishCall(nil), b.published...)
}

func newTestClient(b *fakeBroker) *Client {
	return &Client{inner: b, topicPrefix: "homeassistant", discoveredSensors: make(map[string]bool)}
}

const (
	airConfigTopic = "homeassistant/sensor/stri_bocas_air_temperature/config"
	airStateTopic  = "homeassistant/sensor/stri_bocas_air_temperature/state"
)

func TestPublishReadingSendsDiscoveryOnce(t *testing.T) {
	b := &fakeBroker{}
	c := newTestClient(b)
	r := vision.SensorReading{Name: "air_temperature", Value: 27.4, Unit: "°C", Chart: "bocas_24hrs"}

	c.PublishReading(r)
	c.PublishReading(r)

	calls := b.calls()
	var topics []string
	for _, call := range calls {
		topics = append(topics, call.topic)
		if !call.retained {
			t.Errorf("publish to %s not retained", call.topic)
		}
	}
	if want := []string{airConfigTopic, airStateTopic, airStateTopic}; !reflect.DeepEqual(topics, want) {
		t.Fatalf("published topics = %v, want %v", topics, want)
	}

	var state StatePayload
	if err := json.Unmarshal(calls[1].payload, &state); err != nil {
		t.Fatalf("state payload: %v", err)
	}
	if state.Value != 27.4 || state.Unit != "°C" {
		t.Errorf("state = %+v, want value 27.4 °C", state)
	}
	if _, err := time.Parse(time.RFC3339, state.Timestamp); err != nil {
		t.Errorf("state timestamp %q is not RFC 3339: %v", state.Timestamp, err)
	}
}

func TestPublishReadingRetriesDiscoveryAfterFailure(t *testing.T) {
	b := &fakeBroker{failTopics: map[string]bool{airConfigTopic: true}}
	c := newTestClient(b)
	r := vision.SensorReading{Name: "air_temperature", Value: 27.4, Unit: "°C"}

	// Without discovery, HA has no entity to attach state to, so no state is sent.
	c.PublishReading(r)
	if calls := b.calls(); len(calls) != 0 {
		t.Fatalf("published %d message(s) after discovery failed, want none", len(calls))
	}

	b.mu.Lock()
	b.failTopics = nil
	b.mu.Unlock()
	c.PublishReading(r)
	if calls := b.calls(); len(calls) != 2 || calls[0].topic != airConfigTopic {
		t.Fatalf("after recovery published %+v, want discovery then state", calls)
	}
}

// TestPruneStaleDiscovery covers the startup cleanup that deletes live HA
// entities: only retained configs for sensors the bridge no longer publishes
// may be tombstoned. It waits out the client's 2 s retained-message window.
func TestPruneStaleDiscovery(t *testing.T) {
	staleTopic := "homeassistant/sensor/stri_bocas_old_sensor/config"
	b := &fakeBroker{retained: []fakeMessage{
		{airConfigTopic, []byte(`{"unique_id":"stri_bocas_air_temperature"}`)},
		{staleTopic, []byte(`{"unique_id":"stri_bocas_old_sensor"}`)},
		{"homeassistant/sensor/stri_bocas_gone/config", nil}, // already tombstoned
		{"homeassistant/sensor/stri_bocas_junk/config", []byte(`not json`)},
		{"homeassistant/sensor/stri_bocas_no_id/config", []byte(`{"name":"x"}`)},
	}}
	c := newTestClient(b)

	c.PruneStaleDiscovery([]string{"air_temperature", "wind_direction"})

	wildcard := "homeassistant/sensor/stri_bocas_+/config"
	if !reflect.DeepEqual(b.subscribed, []string{wildcard}) || !reflect.DeepEqual(b.unsubscribed, []string{wildcard}) {
		t.Errorf("subscribed %v / unsubscribed %v, want %s for both", b.subscribed, b.unsubscribed, wildcard)
	}

	calls := b.calls()
	sort.Slice(calls, func(i, j int) bool { return calls[i].topic < calls[j].topic })
	want := []publishCall{{staleTopic, true, []byte{}}}
	if !reflect.DeepEqual(calls, want) {
		t.Errorf("prune published %+v, want only an empty retained payload to %s", calls, staleTopic)
	}
}
