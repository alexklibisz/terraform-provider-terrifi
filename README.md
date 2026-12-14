# terrifi

Yet another Terraform provider for UniFi.

## Introduction

This is my attempt at making a working Terraform provider to manage my home UniFi network.

Much of this code was written with help from AI coding agents, especially Claude Code.

Compared to existing UniFi providers ([paultyng](https://github.com/paultyng/terraform-provider-unifi), [filipowm](https://github.com/filipowm/terraform-provider-unifi), [ubiquiti-community](https://github.com/ubiquiti-community/terraform-provider-unifi)), Terrifi is a nearly-from-scratch implementation with a particular focus on extensive testing, including hardware-in-the-loop testing.

## Docs

- [OpenTofu Registry](https://search.opentofu.org/provider/alexklibisz/terrifi/latest)
- [Provider](./docs/index.md)
- [CLI](./docs/index.md#cli)
- [Introductory Blog Post](https://alexklibisz.com/2026/03/07/terrifi)
- [Development](./docs/development.md)
- [Validation coverage](./docs/guides/validation-coverage.md)
