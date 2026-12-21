# stri-data-bridge

[![ci](https://github.com/AMcPherran/stri-data-bridge/actions/workflows/ci.yml/badge.svg)](https://github.com/AMcPherran/stri-data-bridge/actions/workflows/ci.yml)

A Go service that scrapes environmental sensor data from the [Smithsonian Tropical Research Institute](https://biogeodb.stri.si.edu/physical_monitoring/) (STRI) physical monitoring station at Bocas del Toro, Panama, and publishes it to [Home Assistant](https://www.home-assistant.io/) via [MQTT Discovery](https://www.home-assistant.io/integrations/mqtt/#mqtt-discovery).

The STRI monitoring site only publishes data as PNG chart images: there is no API, JSON or CSV feed. This bridge downloads those images on a schedule, reads the latest value off each chart with Tesseract OCR, and publishes the values as properly typed Home Assistant sensors, with device classes, units and automatic cleanup of stale entities.

**Who it's for:** anyone in or around Bocas del Toro who runs Home Assistant and wants live local weather, sea-state and water-quality readings next to their own sensors. It's also a worked example of turning a human-only data source (rendered charts) into a machine-readable feed.

This is an independent project. It is not affiliated with or endorsed by the Smithsonian Institution. The data belongs to STRI's physical monitoring program, so please credit them when you use it, and keep the poll interval modest.

## Sensors

All sensors appear in Home Assistant under one device, **STRI Bocas del Toro**.

### Atmospheric (`Bocas_24hrs.png`)
| Sensor | Unit |
|---|---|
| Air Temperature | °C |
| Relative Humidity | % |
| Wind Speed | km/h |
| Wind Direction | ° |
| Water Temperature | °C |
| Rainfall | mm |
| Solar Radiation (North) | W/m² |
| Solar Radiation (South) | W/m² |

### EXOsonde Water Quality, Set 1 (`BocasExosonde24H-Set1.png`)
| Sensor | Unit |
|---|---|
| Sonde Water Temperature | °C |
| Specific Conductance | µS/cm |
| Conductivity | mS/cm |
| Total Dissolved Solids | mg/L |
| Salinity | PSU |
| Dissolved Oxygen | % |
| Dissolved Oxygen | mg/L |
| pH | — |
| Sonde Battery Voltage | V |

### EXOsonde Water Quality, Set 2 (`BocasExosonde24H-Set2.png`)
| Sensor | Unit |
|---|---|
| Pressure | psi |
| Depth | m |
| Turbidity | FNU |
| Phycocyanin | RFU |
| Chlorophyll-a | µg/L |
| fDOM | QSU |
| fDOM | RFU |

### Sea Level (`Bocas_sealevel24hrs.png`)
| Sensor | Unit |
|---|---|
| Tide Level | m |
| Tide Offset | m |
| Battery Voltage | V |

## How it works

```
STRI physical monitoring site (PNG charts only)
   │  HTTP GET on a schedule (conditional: unchanged charts are skipped)
   ▼
stri-data-bridge
   ├─ fetcher        download each chart; remember Last-Modified
   ├─ vision         crop each "Latest Value" box → enhance → binarize → 2× scale → Tesseract
   │                 parse "27.4 °C"-style text; repair known OCR garbles
   ├─ homeassistant  map each sensor to a device class, unit and state class
   └─ mqttclient     publish retained discovery + state messages; prune stale entities
   │  MQTT
   ▼
MQTT broker → Home Assistant (device "STRI Bocas del Toro")
```

1. **Fetch.** Each chart PNG is downloaded with `If-Modified-Since`, using the `Last-Modified` header from the previous download. A chart that hasn't changed (HTTP 304) is skipped without running OCR.
2. **OCR.** Each sensor's value box is cropped from the chart at fixed pixel coordinates (defined in `main.go`), then contrast-stretched, binarized and scaled 2× before Tesseract reads it as a single line. The parser handles negative and comma-formatted numbers, recovers a dropped decimal point where a sensor has a known maximum (pH), and fixes characters Tesseract is known to misread on these charts.
3. **Publish.** Each reading is published as a retained JSON state message. The Home Assistant discovery config is published once per sensor on its first reading. Sensors with a known Home Assistant device class (temperature, humidity, wind, irradiance and so on) always use that class's unit, because Home Assistant rejects units that don't match the class and OCR occasionally garbles the printed unit. Wind direction uses the `measurement_angle` state class.
4. **Prune.** On startup, any retained discovery config left over from a sensor the bridge no longer publishes is deleted by publishing an empty retained payload to its config topic. This removes the stale entity from Home Assistant.

### MQTT topics

With the default `MQTT_TOPIC_PREFIX` of `homeassistant`:

| Topic | Retained | Payload |
|---|---|---|
| `homeassistant/sensor/stri_bocas_<sensor>/config` | yes | Home Assistant discovery config |
| `homeassistant/sensor/stri_bocas_<sensor>/state` | yes | `{"value": 27.4, "unit": "°C", "timestamp": "2026-04-22T12:00:00Z"}` |

`<sensor>` is the snake_case name, e.g. `air_temperature` or `wind_direction`. Any MQTT client can subscribe to the state topics; Home Assistant is not required to consume them.

## Requirements

- Docker with Docker Compose, or Go plus the Tesseract libraries (see [Building from source](#building-from-source))
- An MQTT broker the bridge can reach (e.g. Mosquitto)
- Home Assistant with the MQTT integration enabled, if you want the sensors there

## Quick start (Docker Compose)

1. Copy the example environment file and fill in your broker details:

   ```bash
   cp .env.example .env
   ```

   ```
   MQTT_BROKER=tcp://mqtt.example.com:1883
   MQTT_USERNAME=
   MQTT_PASSWORD=
   ```

2. Build and start the service:

   ```bash
   docker compose up -d --build
   ```

The sensors appear in Home Assistant under the **STRI Bocas del Toro** device within one poll cycle. Follow the logs with `docker compose logs -f`.

### Prebuilt image

Each push to `main` is published as `ghcr.io/amcpherran/stri-data-bridge:sha-<short-commit>`. There is no `latest` tag; pick a tag from the [package page](https://github.com/AMcPherran/stri-data-bridge/pkgs/container/stri-data-bridge).

```bash
docker run -d --name stri-data-bridge --restart unless-stopped \
  -e MQTT_BROKER=tcp://mqtt.example.com:1883 \
  -e MQTT_USERNAME=example-user \
  -e MQTT_PASSWORD=example-password \
  ghcr.io/amcpherran/stri-data-bridge:sha-<short-commit>
```

## Configuration

All configuration is via environment variables.

| Variable | Required | Default | Description |
|---|---|---|---|
| `MQTT_BROKER` | Yes | — | Broker URL, e.g. `tcp://mqtt.example.com:1883` (or `ssl://…:8883` for TLS) |
| `MQTT_USERNAME` | No | — | MQTT username |
| `MQTT_PASSWORD` | No | — | MQTT password |
| `MQTT_CLIENT_ID` | No | `stri-data-bridge` | MQTT client identifier. Must be unique on the broker: two instances with the same ID keep disconnecting each other. |
| `MQTT_TOPIC_PREFIX` | No | `homeassistant` | Root topic for MQTT Discovery |
| `POLL_INTERVAL` | No | `15m` | How often to fetch and OCR the charts (Go duration syntax, e.g. `5m`, `1h`) |
| `STRI_DEBUG_IMAGES` | No | — | Set to any non-empty value to save OCR debug images to `/debug/` |

## Debug images

When `STRI_DEBUG_IMAGES=1` is set, the service writes two kinds of images to `/debug/` (mounted to `./debug-images/` by `docker-compose.yml`, which is git-ignored):

- `stri-debug-<chart>.png`: the full binarized sidebar crop
- `stri-debug-<chart>-box<N>-<sensor>.png`: the preprocessed crop for each sensor value box, exactly what Tesseract receives

Use them to diagnose OCR failures, or to re-measure crop coordinates after the STRI chart layout changes.

### When STRI changes a chart

The crop rectangles in `main.go` are hardcoded pixel coordinates for each chart's current layout, which has been stable for years. If STRI resizes or rearranges a chart, the affected sensors stop updating and the logs show `no value parsed` for them. To fix it, enable debug images, measure the new value-box positions, and update that chart's `Crops`. `go test ./...` checks that every crop still has a matching sensor and fits inside the chart's dimensions.

## Building from source

The OCR package uses [gosseract](https://github.com/otiai10/gosseract), which links Tesseract and Leptonica through cgo. On Debian or Ubuntu:

```bash
sudo apt-get install libtesseract-dev libleptonica-dev tesseract-ocr-eng
go build -o stri-data-bridge .
MQTT_BROKER=tcp://mqtt.example.com:1883 ./stri-data-bridge
```

Use the Go version from `go.mod`. When the binary runs outside Docker it writes debug images to `/debug`, so that directory must exist and be writable if you set `STRI_DEBUG_IMAGES`.

## Running the tests

```bash
gofmt -l .           # should print nothing
go vet ./...
go test -race ./...
```

The tests need the Tesseract and Leptonica development packages to compile and link, but no network, no MQTT broker and no Tesseract language data. They cover the OCR text parsing, unit handling and Home Assistant discovery payloads (including wind direction's `measurement_angle`), fetch caching against a local test server, MQTT publishing and pruning against a fake broker, and the chart crop table. Fixtures live in `testdata/` directories next to each package; the OCR fixtures are text, so no chart images are stored in the repo.

To update the golden discovery payloads after an intentional change, run `go test ./internal/homeassistant -update` and review the diff. Every push and pull request runs the same checks in GitHub Actions (`.github/workflows/ci.yml`).

## Project structure

```
main.go                          Chart definitions (URLs, sensor specs, crop rectangles) and poll loop
charts_test.go                   Sanity checks on the chart definitions
internal/
  config/                        Environment variable loading
  fetcher/                       HTTP fetcher with Last-Modified caching
  vision/                        OCR pipeline and value parsing (testdata/ocr: raw OCR text fixtures)
  homeassistant/                 MQTT Discovery payload builder (testdata/discovery: golden payloads)
  mqttclient/                    MQTT publish helpers and stale-entity pruning
Dockerfile                       Two-stage build: Go + Tesseract headers, then a slim runtime with tesseract-ocr
docker-compose.yml               Local build and run
.github/workflows/ci.yml         gofmt, go vet and go test -race on every push and PR
.github/workflows/image.yml      Builds and pushes the container image on pushes to main
```

## License

[MIT](LICENSE) © 2026 Andrew McPherran
