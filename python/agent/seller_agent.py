from typing import Optional, List, Dict


class SellerAgent:
    def __init__(self, node_id: str):
        self.node_id = node_id
        self.ask_history: List[Dict] = []
        self.sale_count = 0
        self.total_revenue = 0.0

    def generate_bid(self, context: Dict) -> Dict:
        """
        Generate an asking price (seller's bid)
        """
        resources = context["resources"]

        # Check if have GPU to sell
        if resources.get("gpu_available", 0) < 1:
            return {
                "should_bid": False,
                "value": 0,
                "quantity": 0,
                "bid_type": "sell",
                "reasoning": "No GPU available to sell",
            }

        market_history = context.get("market_history", [])
        energy_cost = resources.get("energy_cost", 2.0)

        if market_history:
            avg_price = sum(market_history[-5:]) / min(len(market_history), 5)
        else:
            avg_price = energy_cost * 1.5

        gpu_available = resources.get("gpu_available", 0.0)
        battery = resources.get("battery_level", 100.0)

        # Base ask around average price but never below cost.
        ask = max(avg_price, energy_cost * 1.1)

        # If we have a lot of idle GPU, price more aggressively.
        if gpu_available > 30:
            ask *= 0.9

        # If battery is low, increase price to compensate.
        if battery < 40:
            ask *= 1.1

        # Offer up to 50% of available GPU, capped.
        quantity = min(gpu_available * 0.5, 20.0)

        reasoning = (
            f"Heuristic ask based on energy_cost={energy_cost:.2f}, "
            f"avg_price={avg_price:.2f}, gpu_available={gpu_available:.1f}, battery={battery:.1f}."
        )

        result = {
            "value": float(ask),
            "quantity": float(quantity),
            "bid_type": "sell",
            "reasoning": reasoning,
            "should_bid": quantity > 0,
        }

        self.ask_history.append(result)
        return result

    def update_with_result(self, outcome: Dict):
        """
        Learn from auction outcome
        """
        if outcome.get("won_auction", False):
            self.sale_count += 1
            self.total_revenue += outcome.get("surplus", 0)

            print(f"[{self.node_id}] SOLD! Revenue: ${outcome.get('surplus', 0):.2f}")
        else:
            print(f"[{self.node_id}] No sale - price too high?")

    def get_state(self) -> Dict:
        """
        Return current agent state
        """
        return {
            "total_bids": len(self.ask_history),
            "wins": self.sale_count,
            "average_surplus": self.total_revenue / max(self.sale_count, 1),
            "current_tokens": 0,
        }
