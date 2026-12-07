#!/usr/bin/env bash
# M25 phase 2: the Kafka fixture. Run in WSL (openssl, docker for keytool, kubectl as the ADMIN context).
#
#   kafka-deploy.sh certs    new CA + broker certificate + truststore + passwords in kafka-secrets/
#                            (the M12 material expired on 2026-10-17; it is moved to kafka-secrets/m12-expired/)
#   kafka-deploy.sh apply    secret + ConfigMap + kafka-m25.yaml
#   kafka-deploy.sh wait     broker and Karapace Available, topics created
#   kafka-deploy.sh delete   remove the fixture (the PVC too)
#
# Writes kafka-secrets/m25.env (read by config-m25/kafka/10-orders.yaml). Nothing secret is printed.
set -euo pipefail
HERE=$(cd "$(dirname "$0")" && pwd)
SEC="$HERE/../kafka-secrets"
CTX=${CTX:-gke_huginn-kube-tui_us-east1_huginn-qa}
K="kubectl --context=$CTX -n qa-kafka"
PORT_SASL=${PORT_SASL:-9094}

certs() {
  mkdir -p "$SEC/m12-expired"
  for f in ca.crt ca.key ca.srl broker.crt broker.csr broker.ext.cnf broker.keystore.p12 client.truststore.p12 \
           client-sasl-ssl.properties kafka-plaintext.env server.properties; do
    [ -e "$SEC/$f" ] && mv "$SEC/$f" "$SEC/m12-expired/$f"
  done
  cd "$SEC"
  local ks ts qa; ks=$(openssl rand -hex 16); ts=$(openssl rand -hex 16); qa=$(openssl rand -hex 16)
  openssl req -x509 -newkey rsa:3072 -nodes -keyout ca.key -out ca.crt -days 60 -subj "/CN=huginn-qa-ca" 2>/dev/null
  cat > broker.ext.cnf <<EOF
subjectAltName=DNS:kafka-qa,DNS:kafka-qa.qa-kafka,DNS:kafka-qa.qa-kafka.svc.cluster.local,DNS:localhost,IP:127.0.0.1
extendedKeyUsage=serverAuth
EOF
  openssl req -newkey rsa:2048 -nodes -keyout broker.key -out broker.csr -subj "/CN=kafka-qa" 2>/dev/null
  openssl x509 -req -in broker.csr -CA ca.crt -CAkey ca.key -CAcreateserial -out broker.crt -days 60 -extfile broker.ext.cnf 2>/dev/null
  openssl pkcs12 -export -in broker.crt -inkey broker.key -certfile ca.crt -name kafka-qa -out broker.keystore.p12 -passout "pass:$ks"
  # the truststore in the format Huginn reads (a PKCS12 keystore of trusted certificates), made by keytool
  docker run --rm --user "$(id -u):$(id -g)" -v "$SEC:/s" -w /s eclipse-temurin:21-jre-alpine \
    keytool -importcert -noprompt -alias qa-ca -file ca.crt -keystore client.truststore.p12 -storetype PKCS12 -storepass "$ts" >/dev/null
  rm -f broker.key
  cat > server.properties <<EOF
process.roles=broker,controller
node.id=1
controller.quorum.voters=1@localhost:9093
listeners=PLAINTEXT://:9092,CONTROLLER://:9093,SASL_SSL://:9094,INTERNAL://:9095
advertised.listeners=PLAINTEXT://localhost:9092,SASL_SSL://localhost:$PORT_SASL,INTERNAL://kafka-qa.qa-kafka.svc.cluster.local:9095
inter.broker.listener.name=PLAINTEXT
controller.listener.names=CONTROLLER
listener.security.protocol.map=CONTROLLER:PLAINTEXT,PLAINTEXT:PLAINTEXT,SASL_SSL:SASL_SSL,INTERNAL:PLAINTEXT
sasl.enabled.mechanisms=SCRAM-SHA-512
listener.name.sasl_ssl.scram-sha-512.sasl.jaas.config=org.apache.kafka.common.security.scram.ScramLoginModule required;
ssl.keystore.location=/etc/kafka/secrets/broker.keystore.p12
ssl.keystore.password=$ks
ssl.keystore.type=PKCS12
ssl.key.password=$ks
authorizer.class.name=org.apache.kafka.metadata.authorizer.StandardAuthorizer
allow.everyone.if.no.acl.found=true
num.network.threads=3
num.io.threads=8
socket.request.max.bytes=104857600
log.dirs=/var/lib/kafka/data/logs
num.partitions=1
num.recovery.threads.per.data.dir=1
offsets.topic.replication.factor=1
transaction.state.log.replication.factor=1
transaction.state.log.min.isr=1
log.retention.hours=168
log.segment.bytes=1073741824
log.retention.check.interval.ms=300000
EOF
  # Huginn's environment file: bootstrap is the port-forward of 9094; the truststore path is in 10-orders.yaml
  umask 077
  cat > m25.env <<EOF
KAFKA_BOOTSTRAP=localhost:$PORT_SASL
KAFKA_USER=qa-user
KAFKA_PASSWORD=$qa
KAFKA_TRUSTSTORE_PASSWORD=$ts
EOF
  printf '%s' "$qa" > qa-user-password.txt
  echo "certs: new CA (60 days), broker certificate with SANs, truststore, server.properties, m25.env written"
}

apply() {
  [ -f "$SEC/m25.env" ] || { echo "run certs first" >&2; exit 1; }
  $K get ns >/dev/null 2>&1 || true
  $K create secret generic kafka-qa-tls --from-file=broker.keystore.p12="$SEC/broker.keystore.p12" \
    --from-file=qa-user-password="$SEC/qa-user-password.txt" --dry-run=client -o yaml | $K apply -f -
  $K create configmap kafka-qa-config --from-file=server.properties="$SEC/server.properties" --dry-run=client -o yaml | $K apply -f -
  $K apply -f "$HERE/kafka-m25.yaml"
}

wait_() {
  $K wait --for=condition=Available deploy/kafka-qa --timeout=600s
  $K wait --for=condition=Available deploy/karapace --timeout=300s
  for t in orders orders-dlq orders-avro orders-json; do
    $K exec deploy/kafka-qa -- /opt/kafka/bin/kafka-topics.sh --bootstrap-server localhost:9092 --create --if-not-exists --topic $t --partitions 3 --replication-factor 1
  done
  $K exec deploy/kafka-qa -- /opt/kafka/bin/kafka-topics.sh --bootstrap-server localhost:9092 --list
}

case "${1:-}" in
  certs) certs ;;
  apply) apply ;;
  wait) wait_ ;;
  delete) $K delete -f "$HERE/kafka-m25.yaml" --ignore-not-found; $K delete secret kafka-qa-tls configmap kafka-qa-config --ignore-not-found ;;
  *) echo "usage: $0 certs|apply|wait|delete" >&2; exit 2 ;;
esac
