package com.huginnqa.orchestrator;

import java.math.BigDecimal;
import java.util.List;
import java.util.Optional;

import org.springframework.data.jpa.repository.JpaRepository;
import org.springframework.data.jpa.repository.Modifying;
import org.springframework.data.jpa.repository.Query;
import org.springframework.data.repository.query.Param;
import org.springframework.transaction.annotation.Transactional;

/** One query of each shape the payload view (O) has to lay out: join, subquery, update, WITH. */
interface OrderRepository extends JpaRepository<OrderEntity, Long> {

    @Query("select distinct o from OrderEntity o join fetch o.lines l where o.id = :id")
    Optional<OrderEntity> withLines(@Param("id") Long id);

    @Query("select o from OrderEntity o where o.amount > (select avg(x.amount) from OrderEntity x)")
    List<OrderEntity> aboveAverage();

    @Modifying
    @Transactional
    @Query("update OrderEntity o set o.status = :status where o.id = :id")
    int setStatus(@Param("id") Long id, @Param("status") String status);

    @Query(value = "with recent as (select id, amount from orders order by id desc limit 5) "
            + "select coalesce(sum(amount), 0) from recent", nativeQuery = true)
    BigDecimal recentTotal();
}
