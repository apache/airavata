package org.apache.airavata.helix.impl.task.parsing.kafka;

import org.apache.airavata.helix.impl.task.parsing.ProcessCompletionMessage;
import org.apache.kafka.common.serialization.Deserializer;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;

import java.util.Map;

/** Reads "processId;experimentId;gatewayId". Returns null for anything else, as an exception would stop the consumer. */
public class ProcessCompletionMessageDeserializer implements Deserializer<ProcessCompletionMessage> {

    private static final Logger logger = LoggerFactory.getLogger(ProcessCompletionMessageDeserializer.class);

    @Override
    public void configure(Map<String, ?> configs, boolean isKey) {

    }

    @Override
    public ProcessCompletionMessage deserialize(String topic, byte[] data) {
        String deserialized = new String(data);
        String parts[] = deserialized.split(";");
        if (parts.length != 3) {
            logger.warn("Ignoring an unreadable completion message of {} bytes in {}", data.length, topic);
            return null;
        }
        ProcessCompletionMessage message = new ProcessCompletionMessage();
        message.setProcessId(parts[0]);
        message.setExperimentId(parts[1]);
        message.setGatewayId(parts[2]);
        return message;
    }

    @Override
    public void close() {

    }
}
