{{/*
Labels on every object. Network policies and Services select on
app.kubernetes.io/name, so the component names are fixed: api, work, web,
cloudflared. Postgres pods carry cnpg.io/cluster instead.
*/}}
{{- define "yoububl.labels" -}}
app.kubernetes.io/part-of: yoububl
app.kubernetes.io/managed-by: {{ .Release.Service }}
app.kubernetes.io/instance: {{ .Release.Name }}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version }}
{{- end }}

{{/* Labels of a component's objects and pods: the release labels and its name. */}}
{{- define "yoububl.componentLabels" -}}
{{- include "yoububl.labels" .root }}
app.kubernetes.io/name: {{ .name }}
{{- end }}

{{/* What Services, Deployments, and policies select pods by. */}}
{{- define "yoububl.selectorLabels" -}}
app.kubernetes.io/name: {{ .name }}
app.kubernetes.io/instance: {{ .root.Release.Name }}
{{- end }}

{{/*
Image reference: repository:tag, plus @digest when set. An empty tag is the
chart appVersion; Tilt sets repository and tag for the api and web images.
*/}}
{{- define "yoububl.image" -}}
{{- $tag := .image.tag | default .root.Chart.AppVersion -}}
{{- if .image.digest -}}
{{- printf "%s:%s@%s" .image.repository $tag .image.digest -}}
{{- else -}}
{{- printf "%s:%s" .image.repository $tag -}}
{{- end -}}
{{- end }}

{{- define "yoububl.containerSecurityContext" -}}
{{- toYaml .Values.securityContext.container }}
{{- end }}

{{/* The postgres-clients' connection string, from the CNPG app secret. */}}
{{- define "yoububl.databaseEnv" -}}
- name: YOUBUBL_DATABASE_URL
  valueFrom:
    secretKeyRef:
      name: {{ .Values.postgresql.clusterName }}-app
      key: uri
{{- end }}

{{/*
Object storage settings shared by api, work, and the migrate init container.
S3 endpoint empty: the SDK's AWS endpoints (production, through IRSA).
aws.localCredentials: static keys for the local AWS (moto), which accepts any.
*/}}
{{- define "yoububl.s3Env" -}}
- name: YOUBUBL_S3_BUCKET
  value: {{ required "s3.bucket is required" .Values.s3.bucket | quote }}
- name: YOUBUBL_S3_ENDPOINT
  value: {{ .Values.s3.endpoint | quote }}
- name: AWS_REGION
  value: {{ .Values.aws.region | quote }}
{{- with .Values.aws.localCredentials }}
- name: AWS_ACCESS_KEY_ID
  value: {{ .accessKeyId | quote }}
- name: AWS_SECRET_ACCESS_KEY
  value: {{ .secretAccessKey | quote }}
{{- end }}
{{- end }}

{{/*
extraTrustedCA: a CA the Go containers trust besides the system bundle, for
TLS to the local Auth0 mock and the local AWS through the gateway. Local
only. The env, the mount, and the volume go together.
*/}}
{{- define "yoububl.trustEnv" -}}
{{- if .Values.extraTrustedCA.secretName }}
- name: SSL_CERT_DIR
  value: /etc/ssl/certs:/etc/yoububl/ca
{{- end }}
{{- end }}

{{- define "yoububl.trustMount" -}}
{{- if .Values.extraTrustedCA.secretName }}
- name: extra-ca
  mountPath: /etc/yoububl/ca
  readOnly: true
{{- end }}
{{- end }}

{{- define "yoububl.trustVolume" -}}
{{- if .Values.extraTrustedCA.secretName }}
- name: extra-ca
  secret:
    secretName: {{ .Values.extraTrustedCA.secretName }}
    items:
      - key: {{ .Values.extraTrustedCA.key }}
        path: ca.crt
{{- end }}
{{- end }}

{{/*
DNS in kube-system: CoreDNS (kube-dns on kind, coredns on the platform) and
the platform's node-local-dns cache, which Cilium redirects pod DNS to. An
egress policy must allow both or the pod loses DNS.
*/}}
{{- define "yoububl.egressDNS" -}}
- toEndpoints:
    - matchLabels:
        k8s:io.kubernetes.pod.namespace: kube-system
      matchExpressions:
        - key: k8s-app
          operator: In
          values: [kube-dns, coredns, node-local-dns]
  toPorts:
    - ports:
        - port: "53"
          protocol: UDP
        - port: "53"
          protocol: TCP
{{- end }}

{{- define "yoububl.egressPostgres" -}}
- toEndpoints:
    - matchLabels:
        cnpg.io/cluster: {{ .Values.postgresql.clusterName }}
  toPorts:
    - ports:
        - port: "5432"
          protocol: TCP
{{- end }}

{{/*
The Secret that holds the image signing key: the one the chart writes from
api.imageSigning.devKey (local), or api.imageSigning.existingSecret, which
production must name.
*/}}
{{- define "yoububl.imageSigningSecret" -}}
{{- if .Values.api.imageSigning.devKey -}}
image-signing
{{- else -}}
{{- required "api.imageSigning.existingSecret is required (a Secret holding the signing key), or set api.imageSigning.devKey for a local cluster" .Values.api.imageSigning.existingSecret -}}
{{- end -}}
{{- end }}
