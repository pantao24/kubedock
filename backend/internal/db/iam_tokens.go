package db

// IAMTokenJSON is the public token projection. The credential digest must never
// be serialized in an API response.
const IAMTokenJSON = "(to_jsonb(iam_api_tokens) - 'token_hash')"
