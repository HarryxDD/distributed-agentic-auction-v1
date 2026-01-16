import argparse
import asyncio
import grpc
from concurrent import futures
import sys
import os

sys.path.insert(0, os.path.dirname(__file__))

from agent.buyer_agent import BuyerAgent
from agent.seller_agent import SellerAgent

from grpc_client import agent_pb2
from grpc_client import agent_pb2_grpc


class AgentServicer(agent_pb2_grpc.AgentServiceServicer):
    def __init__(self, agent_type: str, node_id: str = "agent"):
        self.agent_type = agent_type
        self.node_id = node_id

        if agent_type == "buyer":
            self.agent = BuyerAgent(node_id)
            print(f"Buyer agent initialized for {node_id}")
        elif agent_type == "seller":
            self.agent = SellerAgent(node_id)
            print(f"Seller agent initialized for {node_id}")
        else:
            raise ValueError(f"Unknown agent type: {agent_type}")

    def GenerateBid(self, request, context):
        print(
            f"\n[{self.node_id}] Received bid request for round {request.round_number}"
        )

        # Convert protobuf to dict
        bid_context = {
            "node_id": request.node_id,
            "round_number": request.round_number,
            "resources": {
                "cpu_available": request.resources.cpu_available,
                "gpu_available": request.resources.gpu_available,
                "battery_level": request.resources.battery_level,
                "energy_cost": request.resources.energy_cost,
                "token_balance": request.resources.token_balance,
            },
            "tasks": [],
            "market_history": list(request.market_history),
        }

        # Add tasks
        for task in request.tasks:
            bid_context["tasks"].append(
                {
                    "task_id": task.task_id,
                    "gpu_needed": task.gpu_needed,
                    "deadline": task.deadline,
                    "priority": task.priority,
                    "max_budget": task.max_budget,
                }
            )

        decision = self.agent.generate_bid(bid_context)

        # Convert to protobuf response
        response = agent_pb2.BidDecision(
            value=decision.get("value", 0),
            quantity=decision.get("quantity", 0),
            bid_type=decision.get("bid_type", "buy"),
            reasoning=decision.get("reasoning", ""),
            should_bid=decision.get("should_bid", False),
        )

        return response

    def UpdateWithResult(self, request, context):
        outcome = {
            "clearing_price": request.clearing_price,
            "won_auction": request.won_auction,
            "surplus": request.surplus,
            "matched_with": request.matched_with,
        }

        self.agent.update_with_result(outcome)

        return agent_pb2.UpdateResponse(updated=True, message="Result processed")

    def GetAgentState(self, request, context):
        state = self.agent.get_state()

        return agent_pb2.AgentState(
            total_bids=state.get("total_bids", 0),
            wins=state.get("wins", 0),
            average_surplus=state.get("average_surplus", 0),
            current_tokens=state.get("current_tokens", 0),
        )


def serve(agent_type: str, port: int):
    server = grpc.server(futures.ThreadPoolExecutor(max_workers=10))

    agent_pb2_grpc.add_AgentServiceServicer_to_server(
        AgentServicer(agent_type, f"agent-{agent_type}"), server
    )

    # Bind to port (use 0.0.0.0 to listen on all IPv4 interfaces)
    server.add_insecure_port(f"0.0.0.0:{port}")
    server.start()

    print(f"Python {agent_type} agent server started on port {port}")
    print(f"   Waiting for requests from Go node...")
    print(f"   Press Ctrl+C to stop\n")

    try:
        server.wait_for_termination()
    except KeyboardInterrupt:
        print("\nShutting down agent server...")
        server.stop(0)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description="Python Agent Server")
    parser.add_argument(
        "--type",
        required=True,
        choices=["buyer", "seller"],
        help="Agent type: buyer or seller",
    )
    parser.add_argument(
        "--port", type=int, required=True, help="gRPC port to listen on"
    )

    args = parser.parse_args()

    # No external API required for simple heuristic agents; start server directly.
    serve(args.type, args.port)
