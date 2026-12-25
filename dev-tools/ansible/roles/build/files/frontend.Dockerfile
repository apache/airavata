# Builds the web pages of a portal app and exports its Python package with them
FROM node:24 AS build
ARG FRONTEND_DIR
# webpack 4 needs hashes that OpenSSL 3 offers only as legacy, and one of its
# packages declares no support for Node versions after 19
ENV NODE_OPTIONS=--openssl-legacy-provider YARN_IGNORE_ENGINES=1
WORKDIR /src
COPY . .
RUN cd ${FRONTEND_DIR} && yarn --frozen-lockfile && yarn build && rm -rf node_modules /src/.git

FROM scratch
COPY --from=build /src /
