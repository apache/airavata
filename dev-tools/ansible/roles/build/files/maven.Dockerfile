# Builds a Java project and exports only the files that match ARTIFACTS
FROM maven:3.9-eclipse-temurin-21 AS build
WORKDIR /src
COPY . .
RUN --mount=type=cache,target=/root/.m2 mvn -B -ntp -T 4 clean install -DskipTests

FROM scratch
ARG ARTIFACTS
COPY --from=build /src/${ARTIFACTS} /
