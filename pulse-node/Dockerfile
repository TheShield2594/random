FROM node:22-bookworm-slim
WORKDIR /app
COPY package.json *.js ./
COPY public public
RUN install -d -o node /data
USER node
ENV PULSE_HOST=0.0.0.0 PULSE_PORT=4747 PULSE_DB=/data/pulse.db
VOLUME /data
EXPOSE 4747
CMD ["node", "--disable-warning=ExperimentalWarning", "main.js"]
