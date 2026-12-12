# The web app: a Vite build served by unprivileged nginx. Runtime config
# (config.json) and the CSP origins come from env at start, so one image runs
# in every environment. Build context is web/. Writable paths for a read-only
# root filesystem are listed at the top of nginx.conf (emptyDir at /tmp).

# Vite output is arch-independent, so the builder runs on the build host arch.
FROM --platform=$BUILDPLATFORM node:24.23.0-alpine@sha256:c20202e30389495313c0525dea9595a486ff2b09dda6bdf40bf95706e2498a54 AS builder
WORKDIR /build
COPY package.json package-lock.json .npmrc ./
RUN npm ci --no-audit --no-fund
COPY . .
RUN npm run build \
    && find dist -type f \( -name '*.js' -o -name '*.css' -o -name '*.svg' -o -name '*.html' \) -exec gzip -k -9 {} +

FROM nginxinc/nginx-unprivileged:1.30.6-alpine@sha256:f5116ed4606f3eb015dd4a8e28cb9b351476dc0ad4bc6e9f93b19cec130cdf03
COPY --from=builder /build/dist /usr/share/nginx/html
COPY nginx.conf /etc/nginx/conf.d/default.conf
COPY --chmod=0755 docker-entrypoint.sh /yoububl-entrypoint.sh
EXPOSE 8080
USER 101
ENTRYPOINT ["/yoububl-entrypoint.sh"]
CMD ["nginx", "-g", "daemon off;"]
