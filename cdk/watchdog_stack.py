import json
from datetime import date
import os
import re
from pathlib import Path
from aws_cdk import (
    Stack, Duration, RemovalPolicy, CfnOutput,
    aws_dynamodb as dynamodb,
    aws_logs as logs,
    aws_s3 as s3,
    aws_sqs as sqs,
    aws_lambda as lambda_,
    aws_lambda_event_sources as lambda_events,
    aws_events as events,
    aws_scheduler as scheduler,
    aws_events_targets as targets,
    aws_apigateway as apigw,
    aws_iam as iam,
    aws_cloudfront as cloudfront,
    aws_cloudfront_origins as origins,
    aws_cloudwatch as cloudwatch,
    aws_cloudwatch_actions as cw_actions,
    aws_sns as sns,
    aws_budgets as budgets,
    aws_s3_deployment as s3_deploy,
    aws_certificatemanager as acm,
)
from constructs import Construct


class WatchdogStack(Stack):
    def __init__(self, scope: Construct, id: str, **kwargs):
        super().__init__(scope, id, **kwargs)

        gemini_api_key = os.environ.get("GEMINI_API_KEY", "dummy-key-for-synth")

        # ── DynamoDB Tables ──────────────────────────────────────────────
        councils_table = dynamodb.Table(
            self, "CouncilsTable",
            table_name="watchdog-councils",
            time_to_live_attribute="pdf_expires_at",
            partition_key=dynamodb.Attribute(name="council_id", type=dynamodb.AttributeType.STRING),
            billing_mode=dynamodb.BillingMode.PAY_PER_REQUEST,
            point_in_time_recovery=True, # Autorise la restauration à la seconde près
            removal_policy=RemovalPolicy.RETAIN # Empêche la suppression de la DB si tu supprimes la stack
        )
        councils_table.add_global_secondary_index(
            index_name="newsletter_campaign_id-index",
            partition_key=dynamodb.Attribute(name="newsletter_campaign_id", type=dynamodb.AttributeType.NUMBER),
            projection_type=dynamodb.ProjectionType.INCLUDE,
            non_key_attributes=["qc_status", "newsletter_sent_at"],
        )

        deliberations_table = dynamodb.Table(
            self, "DeliberationsTable",
            table_name="watchdog-deliberations",
            partition_key=dynamodb.Attribute(name="id", type=dynamodb.AttributeType.STRING),
            billing_mode=dynamodb.BillingMode.PAY_PER_REQUEST,
            point_in_time_recovery=True,
            removal_policy=RemovalPolicy.RETAIN,
            stream=dynamodb.StreamViewType.NEW_IMAGE,
        )
        deliberations_table.add_global_secondary_index(
            index_name="council_id-index",
            partition_key=dynamodb.Attribute(name="council_id", type=dynamodb.AttributeType.STRING),
        )

        subscribers_table = dynamodb.Table(
            self, "SubscribersTable",
            table_name="watchdog-subscribers",
            partition_key=dynamodb.Attribute(name="email", type=dynamodb.AttributeType.STRING),
            billing_mode=dynamodb.BillingMode.PAY_PER_REQUEST,
            point_in_time_recovery=True,
            removal_policy=RemovalPolicy.RETAIN,
        )

        # ── S3 Website Bucket (EXISTING) ─────────────────────────────────
        # On référence le bucket existant pour ne pas perdre les données.
        # Les sécurités (versioning, lifecycle, encryption) sont appliquées
        # directement sur le bucket via AWS CLI — voir docs/secure-bucket.sh
        city_config = Path(__file__).with_name("cities") / "begles.json"
        historical_bucket_name = json.loads(city_config.read_text(encoding="utf-8"))["aws"]["existing_s3_bucket"]
        website_bucket = s3.Bucket.from_bucket_name(
            self, "WebsiteBucket",
            historical_bucket_name
        )

        # ── CloudFront Distribution ───────────────────────────────────────
        # ACM cert is REQUIRED. Deploying without it removes the aliases on the
        # existing distribution and breaks the lobservatoiredebegles.fr alias
        # (CloudFront returns 403 for unknown SNI). Fail loudly instead.
        acm_certificate_arn = os.environ.get("ACM_CERTIFICATE_ARN")
        if not acm_certificate_arn:
            raise RuntimeError(
                "ACM_CERTIFICATE_ARN env var is required. "
                "Refusing to deploy CloudFront without an ACM certificate — "
                "doing so would strip the aliases and 403 the production domain. "
                "Export ACM_CERTIFICATE_ARN before running cdk deploy."
            )

        domain_name = os.environ.get("DOMAIN_NAME", "lobservatoiredebegles.fr")
        domain_names = [domain_name, f"www.{domain_name}"]
        cert = acm.Certificate.from_certificate_arn(self, "WebsiteCert", acm_certificate_arn)

        distribution = cloudfront.Distribution(
            self, "WebsiteDistribution",
            default_behavior=cloudfront.BehaviorOptions(
                origin=origins.S3StaticWebsiteOrigin(website_bucket),
                viewer_protocol_policy=cloudfront.ViewerProtocolPolicy.REDIRECT_TO_HTTPS,
                compress=True, # Active GZIP et Brotli automatiquement
            ),
            default_root_object="index.html",
            domain_names=domain_names,
            certificate=cert,
        )

        # ── SQS Queue + DLQ ───────────────────────────────────────────────
        dlq = sqs.Queue(
            self, "PdfDLQ",
            queue_name="watchdog-pdf-dlq",
            retention_period=Duration.days(14),
        )

        pdf_queue = sqs.Queue(
            self, "PdfQueue",
            queue_name="watchdog-pdf-queue",
            visibility_timeout=Duration.minutes(48),
            dead_letter_queue=sqs.DeadLetterQueue(
                # Keep messages alive across the 10-minute Gemini circuit-breaker
                # window; transient quota/provider recovery should not strand an
                # entire council in the DLQ after only three receives.
                max_receive_count=5,
                queue=dlq,
            ),
        )

        # ── Gemini Models ────────────────────────────────────────────────
        worker_model = os.environ.get("GEMINI_PDF_EXTRACT_MODEL") or "gemini-3.5-flash-lite"
        pdf_fact_check_model = os.environ.get("GEMINI_PDF_VERIFY_MODEL") or "gemini-3.8-flash"
        newsletter_fact_check_model = os.environ.get("GEMINI_NEWSLETTER_VERIFY_MODEL") or "gemini-3.8-flash"

        document_scope = os.environ.get("DOCUMENT_API_COUNCIL", "")
        if document_scope and not (
            document_scope == "*" or document_scope.startswith("https://www.mairie-begles.fr/")
        ):
            raise ValueError("Invalid DOCUMENT_API_COUNCIL")
        document_from = os.environ.get("DOCUMENT_API_FROM_DATE", "")
        if document_scope == "*":
            date.fromisoformat(document_from)
        api_limit = os.environ.get("API_COUNCIL_MICRO_USD") or "0"
        if document_scope and (not api_limit.isascii() or not api_limit.isdecimal() or not 1 <= int(api_limit) <= 5_000_000):
            raise ValueError("A valid API_COUNCIL_MICRO_USD is required for document processing")

        sol_env = {}
        if document_scope:
            version = os.environ.get("OPENAI_SECRET_VERSION", "")
            if not re.fullmatch(r"[A-Za-z0-9-]{32,64}", version):
                raise ValueError("OPENAI_SECRET_VERSION must identify the provisioned Sol secret version")
            sol_env["OPENAI_API_KEY"] = (
                "{{resolve:secretsmanager:watchdogcity-openai-api:SecretString:::" + version + "}}"
            )

        # ── Lambda common config ──────────────────────────────────────────
        council_data_env = {
            "COUNCILS_TABLE": councils_table.table_name,
            "DELIBERATIONS_TABLE": deliberations_table.table_name,
        }

        # ── Lambda: Orchestrator ──────────────────────────────────────────
        orchestrator = lambda_.Function(
            self, "Orchestrator",
            runtime=lambda_.Runtime.PROVIDED_AL2023,
            architecture=lambda_.Architecture.ARM_64,
            handler="bootstrap",
            code=lambda_.Code.from_asset("../dist/orchestrator.zip"),
            timeout=Duration.minutes(3),
            log_retention=logs.RetentionDays.TWO_WEEKS,
            environment={
                **council_data_env,
                "DOCUMENT_API_COUNCIL": document_scope,
                "DOCUMENT_API_FROM_DATE": document_from,
                "PDF_QUEUE_URL": pdf_queue.queue_url,
            },
        )
        councils_table.grant(orchestrator, "dynamodb:Scan", "dynamodb:GetItem", "dynamodb:PutItem", "dynamodb:UpdateItem")
        deliberations_table.grant(orchestrator, "dynamodb:Query")
        pdf_queue.grant_send_messages(orchestrator)

        # ── Lambda: Worker ────────────────────────────────────────────────
        worker = lambda_.Function(
            self, "Worker",
            runtime=lambda_.Runtime.PROVIDED_AL2023,
            architecture=lambda_.Architecture.ARM_64,
            handler="bootstrap",
            code=lambda_.Code.from_asset("../dist/worker.zip"),
            timeout=Duration.minutes(8),
            memory_size=1024,
            log_retention=logs.RetentionDays.TWO_WEEKS,
            environment={
                **council_data_env,
                "GEMINI_API_KEY": gemini_api_key,
                "DOCUMENT_REVIEW_CONTRACT": "v3",
                "DOCUMENT_REVIEW_PROVIDER": "sol",
                "DOCUMENT_AUTHORIZATION": "council",
                "DOCUMENT_API_COUNCIL": document_scope,
                "DOCUMENT_FOOTER_SHA256": os.environ.get("DOCUMENT_FOOTER_SHA256", ""),
                **sol_env,
                "API_COUNCIL_MICRO_USD": api_limit,
                "GEMINI_MODEL": worker_model,
                "GEMINI_FACT_CHECK_MODEL": pdf_fact_check_model,
            },
        )
        worker.add_event_source(lambda_events.SqsEventSource(
            pdf_queue,
            batch_size=1,
            report_batch_item_failures=True,
        ))
        councils_table.grant(worker, "dynamodb:GetItem", "dynamodb:UpdateItem", "dynamodb:ConditionCheckItem")
        deliberations_table.grant(worker, "dynamodb:ConditionCheckItem", "dynamodb:GetItem", "dynamodb:PutItem", "dynamodb:UpdateItem")

        # ── Lambda: Publisher ─────────────────────────────────────────────
        publisher = lambda_.Function(
            self, "Publisher",
            runtime=lambda_.Runtime.PROVIDED_AL2023,
            architecture=lambda_.Architecture.ARM_64,
            handler="bootstrap",
            code=lambda_.Code.from_asset("../dist/publisher.zip"),
            timeout=Duration.minutes(5),
            log_retention=logs.RetentionDays.TWO_WEEKS,
            environment={**council_data_env, "WEBSITE_BUCKET": website_bucket.bucket_name},
        )
        councils_table.grant(publisher, "dynamodb:Scan", "dynamodb:GetItem", "dynamodb:UpdateItem")
        deliberations_table.grant_read_data(publisher)
        website_bucket.grant_put(publisher)
        publisher.grant_invoke(orchestrator)
        orchestrator.add_environment("PUBLISHER_FUNCTION_NAME", publisher.function_name)


        # ── Lambda: Aggregator ───────────────────────────────────────────
        aggregator = lambda_.Function(
            self, "Aggregator",
            runtime=lambda_.Runtime.PROVIDED_AL2023,
            architecture=lambda_.Architecture.ARM_64,
            handler="bootstrap",
            code=lambda_.Code.from_asset("../dist/aggregator.zip"),
            timeout=Duration.minutes(5),
            log_retention=logs.RetentionDays.TWO_WEEKS,
            environment=council_data_env,
        )
        aggregator.add_event_source(lambda_events.DynamoEventSource(
            deliberations_table,
            starting_position=lambda_.StartingPosition.LATEST,
            batch_size=1,
            retry_attempts=2,
        ))
        councils_table.grant(aggregator, "dynamodb:GetItem", "dynamodb:UpdateItem")
        deliberations_table.grant_read_data(aggregator)
        aggregator.grant_invoke(orchestrator)
        orchestrator.add_environment("AGGREGATOR_FUNCTION_NAME", aggregator.function_name)

        # ── Lambda: Validator (QC gateway) ───────────────────────────────────
        validator_gemini_model = os.environ.get("GEMINI_NEWSLETTER_WRITE_MODEL") or "gemini-3.8-flash"
        validator = lambda_.Function(
            self, "Validator",
            runtime=lambda_.Runtime.PROVIDED_AL2023,
            architecture=lambda_.Architecture.ARM_64,
            handler="bootstrap",
            code=lambda_.Code.from_asset("../dist/validator.zip"),
            timeout=Duration.minutes(10),
            memory_size=512,
            log_retention=logs.RetentionDays.TWO_WEEKS,
            environment={
                "COUNCILS_TABLE": councils_table.table_name,
                "DELIBERATIONS_TABLE": deliberations_table.table_name,
                "GEMINI_API_KEY": gemini_api_key,
                "API_COUNCIL_MICRO_USD": api_limit,
                "DOCUMENT_API_COUNCIL": document_scope,
                "GEMINI_MODEL": validator_gemini_model,
                "GEMINI_FACT_CHECK_MODEL": newsletter_fact_check_model,
                "PUBLISHER_FUNCTION_NAME": publisher.function_name,
                "NOTIFIER_FUNCTION_NAME": "placeholder",  # overridden below after notifier is defined
            },
        )
        councils_table.grant(validator, "dynamodb:GetItem", "dynamodb:Query", "dynamodb:Scan", "dynamodb:UpdateItem")
        deliberations_table.grant(validator, "dynamodb:Query", "dynamodb:Scan")
        publisher.grant_invoke(validator)
        # notifier.grant_invoke(validator) added after notifier is defined
        # Aggregator routes completions through QC gateway
        validator.grant_invoke(orchestrator)
        orchestrator.add_environment("VALIDATOR_FUNCTION_NAME", validator.function_name)
        validator.grant_invoke(aggregator)
        aggregator.add_environment("VALIDATOR_FUNCTION_NAME", validator.function_name)

        # ── Newsletter & Contact config ───────────────────────────────────
        site_url = os.environ.get("SITE_URL", "https://www.lobservatoiredebegles.fr")
        sender_email = os.environ.get("SENDER_EMAIL", "newsletter@lobservatoiredebegles.fr")
        contact_sender = os.environ.get("CONTACT_SENDER", f"contact@{domain_name}")
        admin_email = os.environ.get("ADMIN_EMAIL", "")
        ses_identity_arns = [
            f"arn:aws:ses:{self.region}:{self.account}:identity/lobservatoiredebegles.fr",
        ]

        # ── Lambda: SubscribeFunction ─────────────────────────────────────
        mail_api_key = os.environ.get("BREVO_API_KEY", "")
        brevo_list_id = os.environ.get("BREVO_LIST_ID", "2")
        brevo_template_id = os.environ.get("BREVO_TEMPLATE_ID", "1")
        brevo_newsletter_template_id = os.environ.get("BREVO_NEWSLETTER_TEMPLATE_ID", "7")
        webhook_secret = os.environ.get("WEBHOOK_SECRET", "")

        # ── Lambda: Notifier ──────────────────────────────────────────────
        notifier_dlq = sqs.Queue(
            self, "NotifierDLQ",
            queue_name="watchdog-notifier-dlq",
            retention_period=Duration.days(14),
        )

        # ── Notifier DLQ Alarm ────────────────────────────────────────────
        notifier_dlq_alarm_topic = sns.Topic(self, "NotifierDLQAlarmTopic")
        qc_alarm_topic = sns.Topic(self, "QcQuarantinedAlarmTopic")
        ops_email = os.environ.get("OPS_EMAIL", "").strip()
        if not ops_email or not admin_email.strip():
            raise ValueError("OPS_EMAIL and ADMIN_EMAIL are required")

        for topic in (notifier_dlq_alarm_topic, qc_alarm_topic):
            sns.CfnSubscription(topic, "OpsEmail", topic_arn=topic.topic_arn,
                                protocol="email", endpoint=ops_email)

        # A successful Lambda invocation emits Errors=0. One success in
        # any hour resets the window. Fill gaps so older samples cannot mask it.
        hour = Duration.hours(1)
        cloudwatch.Alarm(
            self, "OrchestratorNoSuccess",
            metric=cloudwatch.MathExpression(
                expression="FILL(errors, 1)",
                using_metrics={"errors": orchestrator.metric_errors(
                    statistic="Minimum", period=hour)},
                period=hour,
            ),
            threshold=1,
            evaluation_periods=48,
            comparison_operator=cloudwatch.ComparisonOperator.GREATER_THAN_OR_EQUAL_TO_THRESHOLD,
            treat_missing_data=cloudwatch.TreatMissingData.BREACHING,
            alarm_description="No successful Orchestrator invocation in 48 hours.",
        ).add_alarm_action(cw_actions.SnsAction(notifier_dlq_alarm_topic))

        budget = budgets.CfnBudget
        budget(self, "MonthlyCost",
            budget=budget.BudgetDataProperty(
                budget_type="COST", time_unit="MONTHLY",
                budget_limit=budget.SpendProperty(amount=2, unit="USD"),
            ),
            notifications_with_subscribers=[
                budget.NotificationWithSubscribersProperty(
                    notification=budget.NotificationProperty(
                        notification_type=kind, comparison_operator="GREATER_THAN",
                        threshold=percent, threshold_type="PERCENTAGE",
                    ),
                    subscribers=[budget.SubscriberProperty(
                        subscription_type="EMAIL", address=ops_email)],
                )
                for kind, percent in (("ACTUAL", 50), ("ACTUAL", 100), ("FORECASTED", 100))
            ],
        )

        cloudwatch.Alarm(
            self, "NotifierDLQAlarm",
            metric=notifier_dlq.metric_approximate_number_of_messages_visible(
                period=Duration.minutes(5),
                statistic="Maximum",
            ),
            threshold=0,
            evaluation_periods=1,
            comparison_operator=cloudwatch.ComparisonOperator.GREATER_THAN_THRESHOLD,
            treat_missing_data=cloudwatch.TreatMissingData.NOT_BREACHING,
            alarm_description="Notifier DLQ non-empty: at least one newsletter failed.",
        ).add_alarm_action(cw_actions.SnsAction(notifier_dlq_alarm_topic))

        # ── PDF DLQ Alarm ─────────────────────────────────────────────────
        cloudwatch.Alarm(
            self, "PdfDLQAlarm",
            metric=dlq.metric_approximate_number_of_messages_visible(
                period=Duration.minutes(5),
                statistic="Maximum",
            ),
            threshold=0,
            evaluation_periods=1,
            comparison_operator=cloudwatch.ComparisonOperator.GREATER_THAN_THRESHOLD,
            treat_missing_data=cloudwatch.TreatMissingData.NOT_BREACHING,
            alarm_description="PDF DLQ non-empty: a message exceeded the PDF queue receive limit.",
        ).add_alarm_action(cw_actions.SnsAction(notifier_dlq_alarm_topic))

        newsletter_releases = dynamodb.Table(
            self, "NewsletterReleases",
            table_name="watchdog-newsletter-releases",
            partition_key=dynamodb.Attribute(name="campaign_id", type=dynamodb.AttributeType.NUMBER),
            billing_mode=dynamodb.BillingMode.PAY_PER_REQUEST,
            removal_policy=RemovalPolicy.RETAIN,
        )
        # Retained outside the website and DynamoDB restore boundary. A
        # policy version is also the enrollment epoch, even after reactivation.
        ledger = s3.Bucket(
            self, "NewsletterLedger", versioned=True, enforce_ssl=True,
            block_public_access=s3.BlockPublicAccess.BLOCK_ALL,
            encryption=s3.BucketEncryption.S3_MANAGED, removal_policy=RemovalPolicy.RETAIN,
        )
        markers = [ledger.arn_for_objects(prefix) for prefix in ("sessions/*", "campaigns/*")]
        ledger.add_to_resource_policy(iam.PolicyStatement(
            effect=iam.Effect.DENY, principals=[iam.AnyPrincipal()],
            actions=["s3:DeleteObject", "s3:DeleteObjectVersion"],
            resources=[ledger.arn_for_objects("*")],
        ))
        ledger.add_to_resource_policy(iam.PolicyStatement(
            effect=iam.Effect.DENY, principals=[iam.AnyPrincipal()],
            actions=["s3:PutObject"], resources=markers,
            conditions={"Null": {"s3:if-none-match": "true"}},
        ))
        policy_object = ledger.arn_for_objects("control/policy.json")
        physical_tables = [t.table_arn for t in (councils_table, deliberations_table, newsletter_releases)]
        transaction_only = {"StringEquals": {"dynamodb:EnclosingOperation": "TransactWriteItems"}}

        # Keep the existing managed policy. Standalone PutItem from older
        # release binaries must no longer grant a production reservation.
        release_operator_policy = iam.ManagedPolicy(
            self, "NewsletterReleaseOperatorPolicy",
            statements=[
                iam.PolicyStatement(actions=["dynamodb:GetItem", "dynamodb:DescribeTable"],
                                    resources=physical_tables),
                iam.PolicyStatement(actions=["dynamodb:PutItem"], resources=[newsletter_releases.table_arn],
                                    conditions=transaction_only),
                iam.PolicyStatement(actions=["dynamodb:PutItem"], resources=[councils_table.table_arn],
                                    conditions={**transaction_only, "ForAllValues:StringLike": {
                                        "dynamodb:LeadingKeys": ["metadata#newsletter#begles#*"]}}),
                iam.PolicyStatement(actions=["dynamodb:UpdateItem"], resources=[councils_table.table_arn],
                                    conditions={**transaction_only, "ForAllValues:StringEquals": {
                                        "dynamodb:Attributes": [
                                            "council_id", "qc_status", "category", "date", "qc_completeness_version",
                                            "site_approval", "expected_pdf_ids", "total_pdfs", "processed_pdfs",
                                            "newsletter_params_json", "newsletter_proof", "newsletter_campaign_id",
                                            "newsletter_reserved", "newsletter_pending_at", "newsletter_sent_at",
                                            "pdf_review_held", "pdf_reviews_pending", "site_publish_pending",
                                            "qc_publish_pending", "newsletter_draft_only", "newsletter_state",
                                            "newsletter_done", "pending_ids", "newsletter_session", "newsletter_checks_ok",
                                        ]}, "Null": {"dynamodb:Attributes": "false"}}),
                iam.PolicyStatement(actions=["dynamodb:UpdateItem"], resources=[councils_table.table_arn],
                                    conditions={"ForAllValues:StringEquals": {"dynamodb:Attributes": [
                                        "council_id", "newsletter_state", "newsletter_reserved",
                                        "newsletter_sent_at", "newsletter_campaign_id",
                                    ]}, "Null": {"dynamodb:Attributes": "false"}}),
                iam.PolicyStatement(actions=["s3:GetObject"], resources=[policy_object]),
                iam.PolicyStatement(actions=["s3:PutObject"], resources=markers),
            ],
        )

        notifier = lambda_.Function(
            self, "Notifier",
            runtime=lambda_.Runtime.PROVIDED_AL2023,
            architecture=lambda_.Architecture.ARM_64,
            handler="bootstrap",
            code=lambda_.Code.from_asset("../dist/notifier.zip"),
            timeout=Duration.minutes(5),
            dead_letter_queue=notifier_dlq,
            log_retention=logs.RetentionDays.TWO_WEEKS,
            environment={
                "COUNCILS_TABLE": councils_table.table_name,
                "BREVO_API_KEY": mail_api_key,
                "BREVO_NEWSLETTER_TEMPLATE_ID": brevo_newsletter_template_id,
                "BREVO_LIST_ID": brevo_list_id,
                "SENDER_EMAIL": sender_email,
                "BREVO_TEST_EMAIL": os.environ.get("BREVO_TEST_EMAIL", admin_email),
                "NEWSLETTER_RELEASES_TABLE": newsletter_releases.table_name,
            },
        )
        # Notifier needs write access to councils to mark newsletter_sent_at
        # for idempotence (prevents duplicate sends on retry / re-aggregation).
        councils_table.grant(notifier, "dynamodb:GetItem", "dynamodb:UpdateItem")
        newsletter_releases.grant(notifier, "dynamodb:GetItem")
        # Two independent Lambda entry points share a Go artifact. The
        # scheduler cannot supply a council, a recipient or an authorization.
        dispatcher = lambda_.Function(
            self, "NewsletterDispatcher", runtime=lambda_.Runtime.PROVIDED_AL2023,
            architecture=lambda_.Architecture.ARM_64, handler="bootstrap",
            code=lambda_.Code.from_asset("../dist/notifier.zip"),
            memory_size=256, timeout=Duration.minutes(5),
            log_retention=logs.RetentionDays.TWO_WEEKS, dead_letter_queue=notifier_dlq,
            environment={
                **council_data_env, "BREVO_API_KEY": mail_api_key,
                "SENDER_EMAIL": sender_email, "BREVO_LIST_ID": brevo_list_id,
                "NEWSLETTER_ROLE": "dispatcher",
                # Separate deployment decision required before any AUTO activation.
                "NEWSLETTER_AUTO_ENABLED": "false",
            },
        )
        for fn in (orchestrator, notifier, dispatcher):
            fn.add_environment("NEWSLETTER_LEDGER_BUCKET", ledger.bucket_name)
            fn.add_environment("NEWSLETTER_RELEASES_TABLE", newsletter_releases.table_name)
            fn.add_environment("DELIBERATIONS_TABLE", deliberations_table.table_name)
            fn.add_to_role_policy(iam.PolicyStatement(
                actions=["dynamodb:DescribeTable"], resources=physical_tables))
            fn.add_to_role_policy(iam.PolicyStatement(actions=["s3:GetObject"], resources=[policy_object]))
            # GetObject can distinguish missing policy (MANUAL) from access denied.
            fn.add_to_role_policy(iam.PolicyStatement(actions=["s3:ListBucket"], resources=[ledger.bucket_arn]))
        for fn in (orchestrator, dispatcher):
            fn.add_environment("NEWSLETTER_TOPIC", notifier_dlq_alarm_topic.topic_arn)
            notifier_dlq_alarm_topic.grant_publish(fn)
        councils_table.grant(dispatcher, "dynamodb:GetItem", "dynamodb:UpdateItem")
        deliberations_table.grant(dispatcher, "dynamodb:GetItem")
        dispatcher.add_to_role_policy(iam.PolicyStatement(
            actions=["dynamodb:PutItem"], resources=[newsletter_releases.table_arn, councils_table.table_arn],
            conditions=transaction_only))
        dispatcher.add_to_role_policy(iam.PolicyStatement(actions=["s3:PutObject"], resources=markers))
        schedule_role = iam.Role(self, "NewsletterClockRole",
                                 assumed_by=iam.ServicePrincipal("scheduler.amazonaws.com"))
        dispatcher.grant_invoke(schedule_role)
        notifier_dlq.grant_send_messages(schedule_role)
        scheduler.CfnSchedule(
            self, "NewsletterClock", schedule_expression="rate(6 hours)",
            flexible_time_window={"mode": "OFF"},
            target=scheduler.CfnSchedule.TargetProperty(
                arn=dispatcher.function_arn, role_arn=schedule_role.role_arn, input="{}",
                dead_letter_config={"arn": notifier_dlq.queue_arn},
                retry_policy={"maximum_retry_attempts": 2, "maximum_event_age_in_seconds": 3600},
            ),
        )
        CfnOutput(self, "NewsletterLedgerBucket", value=ledger.bucket_name)
        # Wire validator → notifier now that notifier is defined.
        notifier.grant_invoke(validator)
        validator.add_environment("NOTIFIER_FUNCTION_NAME", notifier.function_name)

        # Marketing email webhooks report per-recipient delivery events. The
        # handler checks Brevo's campaign and the saved production campaign ID
        # before updating the council's newsletter_sent_at field.
        if webhook_secret:
            brevo_webhook = lambda_.Function(
                self, "BrevoCampaignWebhook",
                runtime=lambda_.Runtime.PROVIDED_AL2023,
                architecture=lambda_.Architecture.ARM_64,
                handler="bootstrap",
                code=lambda_.Code.from_asset("../dist/brevo-webhook.zip"),
                timeout=Duration.seconds(30),
                log_retention=logs.RetentionDays.TWO_WEEKS,
                environment={
                    "COUNCILS_TABLE": councils_table.table_name,
                    "WEBHOOK_SECRET": webhook_secret,
                    "BREVO_API_KEY": mail_api_key,
                    "BREVO_LIST_ID": brevo_list_id,
                },
            )
            councils_table.grant(brevo_webhook, "dynamodb:UpdateItem")
            brevo_webhook.add_to_role_policy(iam.PolicyStatement(
                actions=["dynamodb:Query"],
                resources=[f"{councils_table.table_arn}/index/newsletter_campaign_id-index"],
            ))
            brevo_webhook_url = brevo_webhook.add_function_url(
                auth_type=lambda_.FunctionUrlAuthType.NONE,
            )
            CfnOutput(self, "BrevoWebhookUrl", value=brevo_webhook_url.url)
        else:
            print("WARN: WEBHOOK_SECRET is unset; Brevo webhook is not deployed")

        # ── QcQuarantined alarm ───────────────────────────────────────────────
        cloudwatch.Alarm(
            self, "QcQuarantinedAlarm",
            metric=cloudwatch.Metric(
                namespace="Watchdog",
                metric_name="QcQuarantined",
                statistic="Sum",
                period=Duration.minutes(5),
            ),
            threshold=0,
            evaluation_periods=1,
            comparison_operator=cloudwatch.ComparisonOperator.GREATER_THAN_THRESHOLD,
            treat_missing_data=cloudwatch.TreatMissingData.NOT_BREACHING,
            alarm_description="At least one council was quarantined by the QC gateway.",
        ).add_alarm_action(cw_actions.SnsAction(qc_alarm_topic))

        api = apigw.RestApi(
            self, "WatchdogApi",
            rest_api_name="watchdog-api",
            deploy_options=apigw.StageOptions(stage_name="prod"),
            default_cors_preflight_options=apigw.CorsOptions(
                allow_origins=apigw.Cors.ALL_ORIGINS,
                allow_methods=["GET", "POST", "OPTIONS"],
                allow_headers=["Content-Type"],
            ),
        )

        subscribe_fn = lambda_.Function(
            self, "SubscribeFunction",
            runtime=lambda_.Runtime.PROVIDED_AL2023,
            architecture=lambda_.Architecture.ARM_64,
            handler="bootstrap",
            code=lambda_.Code.from_asset("../dist/subscriber.zip"),
            timeout=Duration.seconds(10),
            log_retention=logs.RetentionDays.TWO_WEEKS,
            environment={
                "TABLE_NAME": subscribers_table.table_name,
                "SENDER_EMAIL": sender_email,
                "MAIL_API_KEY": mail_api_key,
                "BREVO_LIST_ID": brevo_list_id,
                "BREVO_TEMPLATE_ID": brevo_template_id,
                "API_URL": f"https://{api.rest_api_id}.execute-api.{self.region}.amazonaws.com/prod/",
            },
        )
        subscribers_table.grant_read_write_data(subscribe_fn)

        confirmer_fn = lambda_.Function(
            self, "ConfirmerFunction",
            runtime=lambda_.Runtime.PROVIDED_AL2023,
            architecture=lambda_.Architecture.ARM_64,
            handler="bootstrap",
            code=lambda_.Code.from_asset("../dist/confirmer.zip"),
            timeout=Duration.seconds(10),
            log_retention=logs.RetentionDays.TWO_WEEKS,
            environment={
                "TABLE_NAME": subscribers_table.table_name,
                "MAIL_API_KEY": mail_api_key,
                "BREVO_LIST_ID": brevo_list_id,
                "REDIRECTION_URL": f"{site_url}/merci.html",
            },
        )
        subscribers_table.grant_read_write_data(confirmer_fn)

        # ── Lambda: ContactFunction ───────────────────────────────────────
        contact_fn = lambda_.Function(
            self, "ContactFunction",
            runtime=lambda_.Runtime.PROVIDED_AL2023,
            architecture=lambda_.Architecture.ARM_64,
            handler="bootstrap",
            code=lambda_.Code.from_asset("../dist/contact.zip"),
            timeout=Duration.seconds(10),
            log_retention=logs.RetentionDays.TWO_WEEKS,
            environment={
                "SENDER_EMAIL": contact_sender,
                "ADMIN_EMAIL": admin_email,
                "MAIL_API_KEY": mail_api_key,
            },
        )
        contact_fn.add_to_role_policy(iam.PolicyStatement(
            actions=["ses:SendEmail"],
            resources=ses_identity_arns,
        ))

        # ── API Gateway Routing ───────────────────────────────────────────
        api.root.add_resource("subscribe").add_method("POST", apigw.LambdaIntegration(subscribe_fn))
        api.root.add_resource("contact").add_method("POST", apigw.LambdaIntegration(contact_fn))
        api.root.add_resource("confirm").add_method("GET", apigw.LambdaIntegration(confirmer_fn))

        # ── Website Deployment (Architecture Sécurisée) ─────────────────────────────

        # 1. Déploiement Principal : Assets Statiques (Images, Fonts) - SANS Invalidation
        deploy_website = s3_deploy.BucketDeployment(
            self, "DeployWebsite",
            sources=[s3_deploy.Source.asset("../frontend",
                exclude=[
                    "data.json", "index.html", "app.js", "style.css", "input.css",
                    "node_modules/*", "package.json", "package-lock.json", "tailwind.config.js",
                    "*.md", ".gitignore"
                ])],
            destination_bucket=website_bucket,
            cache_control=[s3_deploy.CacheControl.from_string("public, max-age=31536000, immutable")],
            prune=False,  # Ne pas supprimer les fichiers gérés par d'autres déploiements (data.json, etc.)
        )

        # 2. Déploiement de la Configuration (HTML, JS, CSS) - AVEC Invalidation Chirurgicale
        deploy_config = s3_deploy.BucketDeployment(
            self, "DeployWebsiteConfig",
            sources=[s3_deploy.Source.asset("../frontend",
                exclude=["*", "!index.html", "!merci.html", "!app.js", "!style.css"]
            )],
            destination_bucket=website_bucket,            
            distribution=distribution,
            # ON PURGE LES FICHIERS DYNAMIQUES
            distribution_paths=["/index.html", "/merci.html", "/app.js", "/style.css"],
            cache_control=[s3_deploy.CacheControl.from_string("no-cache, no-store, must-revalidate")],
            prune=False,
        )

        # data.json belongs solely to Publisher. Removing the former
        # DeployDataJson resource retains its existing S3 object: CDK
        # BucketDeployment.retain_on_delete defaults to True, and both
        # remaining deployments use prune=False and exclude data.json.
        deploy_config.node.add_dependency(deploy_website)

        # ── Monitoring & Dashboard ────────────────────────────────────────
        dashboard = cloudwatch.Dashboard(self, "WatchdogDashboard", dashboard_name="Watchdog-Begles-Health")
        
        dashboard.add_widgets(
            cloudwatch.GraphWidget(
                title="Lambda Errors",
                left=[
                    orchestrator.metric_errors(label="Orchestrator"),
                    worker.metric_errors(label="Worker"),
                    publisher.metric_errors(label="Publisher"),
                    dispatcher.metric_errors(label="Dispatcher"),
                ],
                width=12
            ),
            cloudwatch.GraphWidget(
                title="SQS Activity",
                left=[
                    pdf_queue.metric_approximate_number_of_messages_visible(label="Messages en attente"),
                    dlq.metric_approximate_number_of_messages_visible(label="Échecs (DLQ)"),
                ],
                width=12
            ),
            cloudwatch.LogQueryWidget(
                title="Gemini — tentatives et tokens par étape",
                log_group_names=[
                    worker.log_group.log_group_name,
                    validator.log_group.log_group_name,
                    notifier.log_group.log_group_name,
                ],
                query_lines=[
                    r"parse @message /(?<attempt>\{.*\})/",
                    "fields jsonParse(attempt) as m",
                    'filter m.event = "gemini_attempt"',
                    "stats count(*) as attempts, pct(m.duration_ms, 95) as p95_ms, "
                    "sum(m.input_tokens) as input_tokens, sum(m.output_tokens) as output_tokens, "
                    "sum(m.thinking_tokens) as thinking_tokens by m.stage, m.requested_model, bin(1d)",
                ],
                width=12,
            )
        )

        # ── EventBridge: Daily trigger (16:00 UTC) ───
        events.Rule(
            self, "DailyTrigger",
            schedule=events.Schedule.cron(hour="16", minute="0"),
            targets=[targets.LambdaFunction(orchestrator)],
        )

        # ── Stack Outputs ─────────────────────────────────────────────────
        CfnOutput(self, "NewsletterReleaseOperatorPolicyArn", value=release_operator_policy.managed_policy_arn)
        CfnOutput(self, "WebsiteUrl", value=website_bucket.bucket_website_url)
        CfnOutput(self, "CloudFrontUrl", value=distribution.distribution_domain_name)
        CfnOutput(self, "ApiUrl", value=api.url)
