package com.huginnqa.payment;

import java.util.List;

import org.springframework.data.jpa.repository.JpaRepository;
import org.springframework.data.jpa.repository.Modifying;
import org.springframework.data.jpa.repository.Query;
import org.springframework.data.repository.query.Param;
import org.springframework.transaction.annotation.Transactional;

/** A join, a subquery and an update; use_sql_comments puts the JPQL in a comment of each statement. */
interface PaymentRepository extends JpaRepository<PaymentEntity, Long> {

    // A list: an order id that could not be read (a body that is not valid JSON) is 0 for every such payment.
    @Query("select distinct p from PaymentEntity p join fetch p.events e where p.orderRef = :orderRef")
    List<PaymentEntity> withEvents(@Param("orderRef") long orderRef);

    @Query("select count(p) from PaymentEntity p where p.amount > (select avg(x.amount) from PaymentEntity x)")
    long aboveAverage();

    @Modifying
    @Transactional
    @Query("update PaymentEntity p set p.status = :status where p.id = :id")
    int setStatus(@Param("id") Long id, @Param("status") String status);
}
