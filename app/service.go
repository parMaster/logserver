package main

import (
	"context"
	"log"
	"strconv"
	"strings"

	"github.com/parMaster/logserver/app/config"
	"github.com/parMaster/logserver/app/metrics"
	"github.com/parMaster/logserver/app/queue"
	"github.com/parMaster/logserver/app/store"
)

type Service struct {
	store.Storer
	q    *queue.Client
	cave *metrics.Cave
}

// RunService consumes messages from mqtt queue, writes them to database
// and keeps the latest cave readings for /metrics
// It is intended to be run as a service/daemon
func RunService(ctx context.Context, config config.Config, cave *metrics.Cave) {

	s := &Service{cave: cave}

	// Initialize database
	var err error
	err = store.Load(ctx, config, &s.Storer)
	if err != nil {
		log.Fatalf("Can't configure database %e", err)
	}

	// Describe subscriptions
	var subs []queue.Subscription
	subs = append(subs, queue.Subscription{
		Topic:    "croco/cave/#",
		Handler:  s.crocoCaveLogs, // either Handler or Messages channel can be used
		Messages: make(chan queue.Message, 10),
	})

	if config.CollectRaw {
		subs = append(subs, queue.Subscription{
			Topic:    "ESP32-A473F53A7D80/p/ds18b20/#",
			Handler:  s.crocoCaveRaw, // either Handler or Messages channel can be used
			Messages: make(chan queue.Message, 10),
		})
	}

	// Inititalize message queue, subscribe to topics
	s.q, err = queue.NewClient(ctx, config, subs...)
	if err != nil {
		log.Fatalf("Can't configure mqtt client %e", err)
	}

	// Start consuming messages
	// Either Handler or Messages channels with consumer goroutine like this can be used
	for _, sub := range subs {
		log.Printf("[INFO] Subscribed to channel on %s", sub.Topic)
		go func(sub queue.Subscription) {
			for {
				select {
				case <-ctx.Done():
					return
				case m := <-sub.Messages:
					sub.Handler(m)
				}
			}
		}(sub)
	}

	<-ctx.Done()
	log.Printf("[INFO] Terminating service")
}

func (s *Service) crocoCaveLogs(m queue.Message) {
	log.Printf("DEBUG [%s] \t %s\r\n", m.Topic, m.Payload)
	// croco/cave/temperature
	// croco/cave/targetTemperature
	// croco/cave/heater
	// croco/cave/light

	topicParts := strings.Split(m.Topic, "/")
	switch topicParts[2] {
	case "temperature":
		s.saveCave("temp", m)
	case "targetTemperature":
		s.saveCave("targetTemp", m)
	case "heater":
		s.saveCave("heater", m)
	case "light":
		s.saveCave("light", m)
	}
}

func (s *Service) saveCave(topic string, m queue.Message) {
	// a retained value may be hours old, so it must not look like a live reading
	if !m.Retained {
		s.cave.Add(topic, m.Payload)
	}
	s.Write(store.Data{Module: "cave", Topic: topic, Value: m.Payload})
}

func (s *Service) crocoCaveRaw(m queue.Message) {
	topic, payload := m.Topic, m.Payload
	// ESP32 probes raw logs
	// ESP32-A473F53A7D80/p/ds18b20/#
	// ESP32-A473F53A7D80/p/ds18b20/1	23.75
	// ESP32-A473F53A7D80/p/ds18b20/2	24.00

	topicParts := strings.Split(topic, "/")
	if len(topicParts) == 4 && topicParts[3] > "0" {
		val, err := strconv.ParseFloat(payload, 64)
		if err != nil {
			log.Printf("ERROR [%s] \t %s \t %e \r\n", topic, payload, err)
			return
		}
		// Ignore invalid values
		if val < 0 || val > 100 {
			return
		}

		log.Printf("DEBUG [%s] \t %s\r\n", topic, payload)
		s.Write(store.Data{Module: "probes", Topic: "ds18b20" + "/" + topicParts[3], Value: payload})
	}
}
