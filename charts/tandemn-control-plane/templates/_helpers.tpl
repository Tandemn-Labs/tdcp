{{- define "tdcp.credentials" -}}
{{ default (printf "pg-auth-%s" .Release.Name) .Values.postgresql.existingSecret }}
{{- end -}}

{{- define "tdcp.resourceMapDatabaseEnv" -}}
- name: DATABASE_URL
  value: "postgres://resource_map_owner@pg-{{ .Release.Name }}/resource_map"
- name: PGPASSWORD
  valueFrom:
    secretKeyRef:
      name: {{ include "tdcp.credentials" . | quote }}
      key: resource-map-password
{{- end -}}
