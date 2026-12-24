FROM maven:3.9.16-eclipse-temurin-21-alpine AS build
WORKDIR /src
COPY pom.xml ./
RUN mvn dependency:go-offline -B
COPY src ./src
RUN mvn package -DskipTests -B

FROM eclipse-temurin:21.0.13_9-jre-alpine
WORKDIR /app
RUN addgroup -S app && adduser -S app -G app
COPY --from=build /src/target/auth-sample-java-spring-1.0.0.jar app.jar
ENV PORT=8080
EXPOSE 8080
USER app
ENTRYPOINT ["java", "-jar", "/app/app.jar"]
