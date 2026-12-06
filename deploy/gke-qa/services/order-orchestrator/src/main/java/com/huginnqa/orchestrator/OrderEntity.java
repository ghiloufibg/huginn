package com.huginnqa.orchestrator;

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

/** An order and its lines, in the in-memory H2: the SQL Hibernate logs is what the J cases read. */
@Entity
@Table(name = "orders")
public class OrderEntity {

    @Id
    @GeneratedValue
    Long id;
    String customer;
    BigDecimal amount;
    String status;

    @OneToMany(mappedBy = "order", cascade = CascadeType.ALL)
    List<Line> lines = new ArrayList<>();

    protected OrderEntity() {
    }

    OrderEntity(String customer, BigDecimal amount) {
        this.customer = customer;
        this.amount = amount;
        this.status = "NEW";
    }

    Long id() {
        return id;
    }

    BigDecimal amount() {
        return amount;
    }

    @Entity
    @Table(name = "order_lines")
    public static class Line {
        @Id
        @GeneratedValue
        Long id;
        @ManyToOne(fetch = FetchType.LAZY)
        @JoinColumn(name = "order_id")
        OrderEntity order;
        String sku;
        int qty;

        protected Line() {
        }

        Line(OrderEntity order, String sku, int qty) {
            this.order = order;
            this.sku = sku;
            this.qty = qty;
        }
    }
}
