# Documentation Delta

## ADDED Requirements

### Requirement: Published documentation and production image
The README and guides SHALL direct readers to the published documentation and
use the official latest ncsync image for production examples, without requiring
a local application-image build.

#### Scenario: Operator starts installation
- **WHEN** an operator follows the recommended setup
- **THEN** the guide identifies `https://ncsync.eastata.com` and uses `ghcr.io/eastata/ncsync:latest`, with Linux ARM64 and existing safety limitations stated accurately.

#### Scenario: Contributor seeks production build details
- **WHEN** a contributor needs to understand production image building
- **THEN** the documentation points to the release workflow rather than duplicating its build procedure.

#### Scenario: Contributor runs local integration
- **WHEN** a contributor reads the local integration instructions
- **THEN** the guide accurately distinguishes its locally built test images from the published production image.
