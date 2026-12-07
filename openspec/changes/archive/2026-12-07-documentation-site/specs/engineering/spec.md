# Engineering Spec Delta

## MODIFIED Requirements

### Requirement: Documentation safety
The root README and examples SHALL remain short, accurate and focused on
end-user setup, configuration and behavior. `docs/` SHALL contain user-facing
and contributor-facing practical guides, not permanent internal constraints.
Permanent internal constraints SHALL live in OpenSpec. Review the README and
examples even for internal changes; update affected content without irrelevant churn.

#### Scenario: Preparing an example
- **WHEN** documentation or test examples are written
- **THEN** they do not expose real credentials or destructive commands and use isolated test data.

#### Scenario: Reporting verification
- **WHEN** an agent reports work or validation results
- **THEN** it does not expose credentials or destructive commands and explains meaningful verification limitations.

