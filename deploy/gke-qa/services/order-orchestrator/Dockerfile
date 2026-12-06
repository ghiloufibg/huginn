FROM maven:3.9-eclipse-temurin-21 AS build
WORKDIR /src
COPY pom.xml .
RUN mvn -B -q dependency:go-offline
COPY src ./src
RUN mvn -B -q package -DskipTests

FROM eclipse-temurin:21-jre-alpine
WORKDIR /app
COPY --from=build /src/target/*.jar app.jar
EXPOSE 8080
# 1.0: a small heap on purpose, see OrderBacklog.java. -XX:+ExitOnOutOfMemoryError
# makes a real JVM heap OOM exit the process at once (rather than limp along
# GC-thrashing), for a clean crash to observe next to a kernel OOMKill.
# 2.0 (M25 chain): BACKLOG_ENABLED=false and JAVA_OPTS=-Xmx300m (JPA, Kafka, 300 KB bodies).
ENV JAVA_OPTS="-Xmx160m"
ENTRYPOINT ["sh", "-c", "exec java $JAVA_OPTS -XX:+ExitOnOutOfMemoryError -jar /app/app.jar"]
