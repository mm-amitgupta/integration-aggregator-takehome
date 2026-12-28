{{- define "integration-aggregator.name" -}}
{{- .Chart.Name -}}
{{- end -}}

{{- define "integration-aggregator.labels" -}}
app.kubernetes.io/name: {{ include "integration-aggregator.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
helm.sh/chart: {{ .Chart.Name }}-{{ .Chart.Version | replace "+" "_" }}
{{- end -}}
