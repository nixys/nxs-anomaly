# Install the Helm integration

## Before you begin

Prepare kubectl access to the target cluster, Helm, the chart for your edition, a namespace and a PostgreSQL database. Create the application environment Secret in that namespace with `NXS_ANOMALY_DB_DSN` and application credentials. [Installation options](INSTALLATION.md). [Install Helm](https://helm.sh/docs/intro/install/).

## Connect and configure

From the repository root, set `RELEASE` to the release name and `NS` to an existing namespace. Add the following block to `values.yaml` using the name of the application Secret. Enable one secret source.

```yaml
existingSecret:
  enabled: true
  name: nxs-anomaly
```

Inspect the rendered resources before installing and running the tests. For UI access configure [Ingress](GUIDE_INGRESS.md) or use `kubectl port-forward`.

```bash
helm template "$RELEASE" deploy/helm/nxs-anomaly -n "$NS" -f values.yaml
helm upgrade --install "$RELEASE" deploy/helm/nxs-anomaly -n "$NS" -f values.yaml --wait
helm test "$RELEASE" -n "$NS"
```

## Verify and troubleshoot

Check pod readiness, /health and one test alert through the worker. Use kubectl describe pod for scheduling or mount failures and inspect API and worker logs for migration or credential errors. Keep versioned values for the next release.

[Deployment reference](DEPLOY.md) · [Integration catalogue](INTEGRATIONS.md)
