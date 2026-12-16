# terrifi

Yet another Terraform provider for UniFi.

## Introduction

I started Terrifi to manage my home UniFi network with Terraform.
There are already several UniFi providers ([paultyng](https://github.com/paultyng/terraform-provider-unifi), [filipowm](https://github.com/filipowm/terraform-provider-unifi), [ubiquiti-community](https://github.com/ubiquiti-community/terraform-provider-unifi)), but I wanted to start from scratch and test the provider against real UniFi hardware.

We maintain our own [UniFi client](./unifi) alongside the provider, so we can adapt to quirks in the UniFi API as we find them.
For example, UniFi can return a WireGuard port as either a number or a string.
The client handles both, so either way you can still import the other networks on your controller.

## Docs

- [OpenTofu Registry](https://search.opentofu.org/provider/alexklibisz/terrifi/latest)
- [Provider](./docs/index.md)
- [CLI](./docs/index.md#cli)
- [Introductory Blog Post](https://alexklibisz.com/2026/03/07/terrifi)
- [Development](./docs/development.md)
- [Validation coverage](./docs/guides/validation-coverage.md)
