import json


def handler(event, context):
    return {"statusCode": 200, "body": json.dumps({"requestId": context.aws_request_id})}
