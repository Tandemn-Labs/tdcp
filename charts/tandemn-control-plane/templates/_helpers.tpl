{{- define "tdcp.nodeSelector" -}}
nodeSelector:
  kubernetes.io/os: linux
  kubernetes.io/arch: amd64
{{- end -}}

{{- define "tdcp.resourceMapServiceName" -}}
rm-{{ .Release.Name }}
{{- end -}}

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

{{- define "tdcp.koiDatabaseEnv" -}}
- name: DATABASE_URL
  value: "postgres://koi_owner@pg-{{ .Release.Name }}/koi?sslmode=prefer"
- name: PGPASSWORD
  valueFrom:
    secretKeyRef:
      name: {{ include "tdcp.credentials" . | quote }}
      key: koi-password
{{- end -}}
