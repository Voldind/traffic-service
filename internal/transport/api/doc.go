// Package api реализует машинный HTTP-контур приёма телеметрии (POST /api/v1/ingest).
//
// Обработчик защищён APIKeyMiddleware (X-API-Key), ограничивает размер тела
// запроса через http.MaxBytesReader, отправляет битые/невалидные пакеты в
// Dead Letter Queue (rejected_events) и возвращает HTTP 429 при переполнении
// буфера конвейера (Backpressure).
package api
