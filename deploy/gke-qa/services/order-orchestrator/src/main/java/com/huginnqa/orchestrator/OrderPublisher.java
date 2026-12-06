package com.huginnqa.orchestrator;

import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.springframework.beans.factory.ObjectProvider;
import org.springframework.beans.factory.annotation.Value;
import org.springframework.kafka.core.KafkaTemplate;
import org.springframework.stereotype.Component;

/**
 * Produces a record of each confirmed order to the orders topic, for the K cases
 * (docs/plan/M25-gke-full-qa.md §3.2). Off unless kafka.enabled=true: the broker
 * exists only from phase 2, and the chain must run without it.
 */
@Component
class OrderPublisher {

    private static final Logger log = LoggerFactory.getLogger(OrderPublisher.class);
    private final ObjectProvider<KafkaTemplate<String, String>> kafka;
    private final boolean enabled;
    private final String topic;

    OrderPublisher(ObjectProvider<KafkaTemplate<String, String>> kafka,
            @Value("${kafka.enabled:false}") boolean enabled,
            @Value("${kafka.topic:orders}") String topic) {
        this.kafka = kafka;
        this.enabled = enabled;
        this.topic = topic;
    }

    void publish(Long orderId, String json) {
        if (!enabled) {
            return;
        }
        kafka.getObject().send(topic, "ORD-" + orderId, json).whenComplete((r, e) -> {
            if (e != null) {
                log.warn("order {} not published to {}: {}", orderId, topic, e.toString());
            }
        });
    }
}
