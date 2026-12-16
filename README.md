# terrifi

Yet another Terraform provider for UniFi.

## Introduction

I started Terrifi to manage my home UniFi network with Terraform.

Compared to existing UniFi providers ([paultyng](https://github.com/paultyng/terraform-provider-unifi), [filipowm](https://github.com/filipowm/terraform-provider-unifi), [ubiquiti-community](https://github.com/ubiquiti-community/terraform-provider-unifi)), Terrifi makes two notable design decisions:

1. **We focus extensively on hardware-in-the-loop testing.** We validate the vast majority of Terrifi's functionality against real UniFi hardware. See [Hardware Testing](https://github.com/alexklibisz/terraform-provider-terrifi/tree/main/testing/hardware) for details. Each resource's documentation includes a table showing what we test in simulation and on hardware.
2. **We implement our own [UniFi API client](./unifi).** This lets us quickly adapt to the many quirks and inconsistencies in the UniFi API. For examples, see the [list of SDK workarounds we removed when we switched to our own client](https://github.com/alexklibisz/terraform-provider-terrifi/commit/5a9d987091e2c5da27a280d8c051327d57bfc4db#diff-a54ff182c7e8acf56acfd6e4b9c3ff41e2c41a31c9b211b2deb9df75d9a478f9).

## Docs

- [OpenTofu Registry](https://search.opentofu.org/provider/alexklibisz/terrifi/latest)
- [Provider](./docs/index.md)
- [CLI](./docs/index.md#cli)
- [Introductory Blog Post](https://alexklibisz.com/2026/03/07/terrifi)
- [Development](./docs/development.md)
- [Validation coverage](./docs/guides/validation-coverage.md)
