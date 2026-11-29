{{/*
Base name of every resource of the application. The MySQL subchart names its
InnoDBCluster (and the router Service) after the release, so application
resources always carry a component suffix: <release>-web, <release>-migrate...
*/}}
{{- define "kube-app.name" -}}
{{- .Chart.Name | trunc 63 | trimSuffix "-" }}
{{- end }}

{{- define "kube-app.fullname" -}}
{{- .Release.Name | trunc 50 | trimSuffix "-" }}
{{- end }}

{{/* Image reference: tag defaults to the chart appVersion. */}}
{{- define "kube-app.image" -}}
{{- printf "%s:%s" .Values.image.repository (.Values.image.tag | default .Chart.AppVersion) }}
{{- end }}

{{- define "kube-app.version" -}}
{{- .Values.image.tag | default .Chart.AppVersion | quote }}
{{- end }}

{{/*
Common labels. Usage: include "kube-app.labels" (dict "ctx" . "component" "web")
*/}}
{{- define "kube-app.labels" -}}
{{ include "kube-app.selectorLabels" . }}
app.kubernetes.io/version: {{ include "kube-app.version" .ctx }}
app.kubernetes.io/part-of: {{ .ctx.Values.partOf }}
app.kubernetes.io/managed-by: {{ .ctx.Values.managedBy | default .ctx.Release.Service }}
helm.sh/chart: {{ printf "%s-%s" .ctx.Chart.Name .ctx.Chart.Version | replace "+" "_" }}
{{- end }}

{{/*
Selector labels: name and instance never change. The component is part of the
selector so that the web Service never selects the pods of the jobs.
*/}}
{{- define "kube-app.selectorLabels" -}}
app.kubernetes.io/name: {{ include "kube-app.name" .ctx }}
app.kubernetes.io/instance: {{ .ctx.Release.Name }}
app.kubernetes.io/component: {{ .component }}
{{- end }}

{{/* Router Service of the InnoDBCluster (named after the release). */}}
{{- define "kube-app.dbHost" -}}
{{- .Values.database.host | default (printf "%s.%s.svc" .Release.Name .Release.Namespace) }}
{{- end }}

{{/* Restricted pod security context shared by every application pod. */}}
{{- define "kube-app.podSecurityContext" -}}
runAsNonRoot: true
runAsUser: {{ .uid }}
runAsGroup: {{ .uid }}
fsGroup: {{ .uid }}
seccompProfile:
  type: RuntimeDefault
{{- end }}

{{- define "kube-app.containerSecurityContext" -}}
allowPrivilegeEscalation: false
readOnlyRootFilesystem: true
capabilities:
  drop: ["ALL"]
{{- end }}

{{/* Environment of the Laravel containers (web and migrations). */}}
{{- define "kube-app.laravelEnv" -}}
envFrom:
  - configMapRef:
      name: {{ include "kube-app.fullname" . }}-config
  - secretRef:
      name: {{ required "secrets.env is required" .Values.secrets.env }}
{{- end }}

{{/* Writable paths of the Laravel image (read-only root filesystem). */}}
{{- define "kube-app.laravelVolumeMounts" -}}
- name: storage
  mountPath: /var/www/html/storage
- name: tmp
  mountPath: /tmp
{{- end }}

{{- define "kube-app.laravelVolumes" -}}
- name: storage
  emptyDir:
    sizeLimit: 64Mi
- name: tmp
  emptyDir:
    sizeLimit: 32Mi
{{- end }}

{{/*
MySQL client connection. The password is written to a client option file in
/tmp (mode 600), never passed on the command line.
Usage: include "kube-app.mysqlClientEnv" (dict "ctx" . "user" "root" "secret" "..." "key" "...")
*/}}
{{- define "kube-app.mysqlClientEnv" -}}
- name: DB_HOST
  value: {{ include "kube-app.dbHost" .ctx | quote }}
- name: DB_PORT
  value: {{ .ctx.Values.database.port | quote }}
- name: DB_CLIENT_USER
  value: {{ .user | quote }}
- name: DB_CLIENT_PASSWORD
  valueFrom:
    secretKeyRef:
      name: {{ .secret }}
      key: {{ .key }}
{{- end }}

{{/* Shell lines creating /tmp/client.cnf from the variables above. */}}
{{- define "kube-app.mysqlClientConfig" -}}
umask 077
printf '[client]\nhost=%s\nport=%s\nuser=%s\npassword=%s\n' \
  "${DB_HOST}" "${DB_PORT}" "${DB_CLIENT_USER}" "${DB_CLIENT_PASSWORD}" > /tmp/client.cnf
unset DB_CLIENT_PASSWORD
{{- end }}
