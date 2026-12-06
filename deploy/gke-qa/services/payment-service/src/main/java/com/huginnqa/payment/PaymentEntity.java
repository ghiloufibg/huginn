package com.huginnqa.payment;

import java.math.BigDecimal;
import java.util.ArrayList;
import java.util.List;

import jakarta.persistence.CascadeType;
import jakarta.persistence.Entity;
import jakarta.persistence.FetchType;
import jakarta.persistence.GeneratedValue;
import jakarta.persistence.Id;
import jakarta.persistence.JoinColumn;
import jakarta.persistence.ManyToOne;
import jakarta.persistence.OneToMany;
import jakarta.persistence.Table;

/** A payment and its events, in the in-memory H2: the SQL Hibernate logs is what the J cases read. */
@Entity
@Table(name = "payments")
public class PaymentEntity {

    @Id
    @GeneratedValue
    Long id;
    long orderRef;
    BigDecimal amount;
    String status;

    @OneToMany(mappedBy = "payment", cascade = CascadeType.ALL)
    List<Event> events = new ArrayList<>();

    protected PaymentEntity() {
    }

    PaymentEntity(long orderRef, BigDecimal amount) {
        this.orderRef = orderRef;
        this.amount = amount;
        this.status = "PENDING";
    }

    Long id() {
        return id;
    }

    @Entity
    @Table(name = "payment_events")
    public static class Event {
        @Id
        @GeneratedValue
        Long id;
        @ManyToOne(fetch = FetchType.LAZY)
        @JoinColumn(name = "payment_id")
        PaymentEntity payment;
        String kind;

        protected Event() {
        }

        Event(PaymentEntity payment, String kind) {
            this.payment = payment;
            this.kind = kind;
        }
    }
}
