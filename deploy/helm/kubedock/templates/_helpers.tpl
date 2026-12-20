{{- define "kubedock.name" -}}{{ default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}{{- end }}
{{- define "kubedock.fullname" -}}{{ if .Values.fullnameOverride }}{{ .Values.fullnameOverride | trunc 63 | trimSuffix "-" }}{{ else }}{{ printf "%s-%s" .Release.Name (include "kubedock.name" .) | trunc 63 | trimSuffix "-" }}{{ end }}{{- end }}
{{- define "kubedock.labels" -}}
app.kubernetes.io/name: {{ include "kubedock.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end }}
{{- define "kubedock.backendSecret" -}}{{ if .Values.backend.existingSecret }}{{ .Values.backend.existingSecret }}{{ else }}{{ include "kubedock.fullname" . }}-backend{{ end }}{{- end }}
{{- define "kubedock.dbHost" -}}{{ if .Values.postgresql.host }}{{ .Values.postgresql.host }}{{ else }}{{ include "kubedock.fullname" . }}-postgres{{ end }}{{- end }}
