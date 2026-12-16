# terrifi

Yet another Terraform provider for UniFi.

## Introduction

I started Terrifi to manage my home UniFi network with Terraform.

Compared to existing UniFi providers ([paultyng](https://github.com/paultyng/terraform-provider-unifi), [filipowm](https://github.com/filipowm/terraform-provider-unifi), [ubiquiti-community](https://github.com/ubiquiti-community/terraform-provider-unifi)), Terrifi makes two notable design decisions:

1. **We focus extensively on hardware-in-the-loop testing.** We validate the vast majority of Terrifi's functionality against real UniFi hardware. See [Hardware Testing](https://github.com/alexklibisz/terraform-provider-terrifi/tree/main/testing/hardware) for details. Each resource's documentation includes a table showing what we test in simulation and on hardware.
2. **We implement our own [UniFi API client](./unifi).** This lets us quickly adapt to the many quirks and inconsistencies in the UniFi API ([[1]](https://github.com/alexklibisz/terraform-provider-terrifi/commit/5a9d987091e2c5da27a280d8c051327d57bfc4db#diff-8ca9bb0443b5e00a64353ba5da65752f8e3af9e4b766dc4df4081c7867565dd9L3-L18), [[2]](https://github.com/alexklibisz/terraform-provider-terrifi/commit/5a9d987091e2c5da27a280d8c051327d57bfc4db#diff-b09c020153d3aacbe0fa21b0ea6c0091ca85ec6ebe27c3adeea2e39e6e053d09L3-L30), [[3]](https://github.com/alexklibisz/terraform-provider-terrifi/commit/5a9d987091e2c5da27a280d8c051327d57bfc4db#diff-8d06a3d9b8bd1e6c54a47d7cfa788d427200a14df0baf1b07398dcd6d48e30e8L3-L31), [[4]](https://github.com/alexklibisz/terraform-provider-terrifi/commit/5a9d987091e2c5da27a280d8c051327d57bfc4db#diff-40e7c7c76a96af503d0dd4a59122a0e258d22eeb0f34976cf5394482b0b37852L3-L12), [[5]](https://github.com/alexklibisz/terraform-provider-terrifi/commit/5a9d987091e2c5da27a280d8c051327d57bfc4db#diff-c580a6e994e6b66b31c453596b9968e4ee9d5b18ca0c111e9d2875497fa08dc2L508-L517), [[6]](https://github.com/alexklibisz/terraform-provider-terrifi/commit/5a9d987091e2c5da27a280d8c051327d57bfc4db#diff-22431681713cb2e6b42c10ee92f16be3475dc0831124f92cc17cc4426eb51ba4L3-L25)).

## Docs

- [OpenTofu Registry](https://search.opentofu.org/provider/alexklibisz/terrifi/latest)
- [Provider](./docs/index.md)
- [CLI](./docs/index.md#cli)
- [Introductory Blog Post](https://alexklibisz.com/2026/03/07/terrifi)
- [Development](./docs/development.md)
- [Validation coverage](./docs/guides/validation-coverage.md)
