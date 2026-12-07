"""Registered alternative judge following the original judge subscription limit."""
JUDGE = 'gpt-6.2-astra'


def configure(pilot):
    pilot.subscription_adapter.MODELS[JUDGE] = 'openai'
    pilot.MODELS['judge'] = JUDGE
